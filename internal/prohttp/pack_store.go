package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/agentpack"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
)

var segment = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,120}$`)
var badSource = errors.New("expected a public GitHub repository, release or raw file")

func githubPackURL(source string, catalog bool) (string, error) {
	u, e := url.Parse(source)
	if e != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return "", badSource
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for _, part := range parts {
		if !segment.MatchString(part) {
			return "", badSource
		}
	}
	suffix := "agent.cavitate"
	extension := ".cavitate"
	if catalog {
		suffix = "catalog.json"
		extension = ".json"
	}
	if u.Host == "raw.githubusercontent.com" && len(parts) >= 4 && strings.HasSuffix(u.Path, extension) {
		return source, nil
	}
	if u.Host != "github.com" || len(parts) < 2 {
		return "", badSource
	}
	repo := strings.Join(parts[:2], "/")
	if len(parts) == 2 {
		return "https://raw.githubusercontent.com/" + repo + "/HEAD/" + suffix, nil
	}
	if len(parts) >= 5 && parts[2] == "blob" {
		return githubPackURL("https://raw.githubusercontent.com/"+repo+"/"+strings.Join(parts[3:], "/"), catalog)
	}
	if parts[2] == "releases" {
		base := "https://github.com/" + repo + "/releases/"
		if len(parts) == 3 || len(parts) == 4 && parts[3] == "latest" {
			return base + "latest/download/" + suffix, nil
		}
		if len(parts) == 5 && parts[3] == "tag" {
			return base + "download/" + parts[4] + "/" + suffix, nil
		}
		if len(parts) == 6 && parts[3] == "download" && strings.HasSuffix(parts[5], extension) {
			return source, nil
		}
	}
	return "", badSource
}
func (s modelConnections) fetchPack(ctx context.Context, source string, catalog bool) ([]byte, error) {
	target, e := githubPackURL(source, catalog)
	if e != nil {
		return nil, e
	}
	client := http.Client{Transport: s.packTransport, Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || r.URL.Scheme != "https" || r.URL.User != nil {
			return badSource
		}
		switch r.URL.Host {
		case "github.com":
			_, err := githubPackURL(r.URL.String(), catalog)
			return err
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return nil
		}
		return badSource
	}}
	req, e := http.NewRequestWithContext(ctx, "GET", target, nil)
	if e != nil {
		return nil, badSource
	}
	res, e := client.Do(req)
	if e != nil {
		return nil, badSource
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > agentpack.Limit {
		return nil, badSource
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, agentpack.Limit+1))
	if e != nil || len(b) > agentpack.Limit {
		return nil, badSource
	}
	return b, nil
}
func (s modelConnections) packCatalog(w http.ResponseWriter, r *http.Request) {
	var in struct{ Source string }
	if !readModelJSON(w, r, &in) {
		return
	}
	raw, e := s.fetchPack(r.Context(), in.Source, true)
	var entries []struct{ Name, Version, Source, Category, Description, Author, License string }
	if e != nil || json.Unmarshal(raw, &entries) != nil || len(entries) > 200 {
		modelError(w, 400, "invalid GitHub catalog")
		return
	}
	for _, x := range entries {
		if _, e := githubPackURL(x.Source, false); e != nil {
			modelError(w, 400, "invalid GitHub source")
			return
		}
	}
	proauth.WriteJSON(w, 200, entries)
}
