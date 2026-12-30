package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/proauth"
)

type imageModelCatalog struct {
	Models     []string `json:"models"`
	HostModels []string `json:"host_models"`
	Source     string   `json:"source"`
}

type imageCatalogModel struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Slug             string   `json:"slug"`
	OutputModalities []string `json:"output_modalities"`
	Architecture     struct {
		OutputModalities []string `json:"output_modalities"`
	} `json:"architecture"`
	Capabilities struct {
		ImageGeneration bool `json:"image_generation"`
	} `json:"capabilities"`
	SupportedMethods []string `json:"supportedGenerationMethods"`
}

func (m imageCatalogModel) imageID(google bool) string {
	id := m.ID
	if id == "" {
		id = m.Slug
	}
	if id == "" {
		id = strings.TrimPrefix(m.Name, "models/")
	}
	if strings.TrimSpace(id) == "" || len(id) > 256 {
		return ""
	}
	hasImage := func(modalities []string) bool { return slices.Contains(modalities, "image") }
	if hasImage(m.OutputModalities) || hasImage(m.Architecture.OutputModalities) || m.Capabilities.ImageGeneration {
		return id
	}
	// Some catalogs publish IDs without output capability metadata. These naming
	// families denote generators; vision/input-image support alone is insufficient.
	name := strings.ToLower(id)
	if google {
		if strings.HasPrefix(name, "gemini-") && (strings.Contains(name, "-image") || strings.Contains(name, "nano-banana")) {
			return id
		}
	} else if strings.HasPrefix(name, "gpt-image-") || strings.Contains(name, "/gpt-image-") {
		return id
	}
	return ""
}

func (s modelConnections) imageModels(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	connection, ok := s.connection(w, r)
	if !ok {
		return
	}
	catalog := imageModelCatalog{Models: []string{}, HostModels: []string{}, Source: "provider"}
	var response *http.Response
	var err error
	if connection.Provider == codexProvider {
		response, err = s.providerRequest(r.Context(), connection, http.MethodGet, "/models?client_version=0.159.0", nil)
	} else if connection.Provider != "" {
		modelError(w, 409, "select an API-key connection or Codex OAuth for images")
		return
	} else if base, google := googleImageBase(connection); google {
		// The native catalog contains capability metadata and supports pagination.
		target := base + "/models?pageSize=1000"
		for page := 0; page < 10; page++ {
			request, requestErr := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
			if requestErr != nil {
				err = requestErr
				break
			}
			request.Header.Set("x-goog-api-key", connection.APIKey)
			var upstream *http.Response
			upstream, err = s.client.Do(request)
			if err != nil {
				break
			}
			if upstream.StatusCode != 200 {
				upstream.Body.Close()
				err = errors.New("catalog request failed")
				break
			}
			var batch struct {
				Models []imageCatalogModel `json:"models"`
				Next   string              `json:"nextPageToken"`
			}
			err = json.NewDecoder(io.LimitReader(upstream.Body, 4<<20)).Decode(&batch)
			upstream.Body.Close()
			if err != nil {
				break
			}
			for _, model := range batch.Models {
				if id := model.imageID(true); id != "" {
					catalog.Models = append(catalog.Models, id)
				}
			}
			if batch.Next == "" {
				s.writeImageModels(w, catalog)
				return
			}
			target = base + "/models?pageSize=1000&pageToken=" + url.QueryEscape(batch.Next)
			if page == 9 {
				err = errors.New("image model catalog exceeds page limit")
			}
		}
		modelError(w, 502, "could not load Gemini image models; check the connection and try again")
		return
	} else {
		response, err = s.upstream(r.Context(), http.MethodGet, connection.BaseURL+"/models", connection.APIKey, nil)
	}
	if err != nil {
		modelError(w, 502, "could not load image models; check the connection and try again")
		return
	}
	defer response.Body.Close()
	var models struct {
		Data   []imageCatalogModel `json:"data"`
		Models []imageCatalogModel `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&models) != nil {
		modelError(w, 502, "invalid image model catalog from provider")
		return
	}
	for _, model := range append(models.Data, models.Models...) {
		if id := model.imageID(false); id != "" {
			catalog.Models = append(catalog.Models, id)
		}
		if connection.Provider == codexProvider && model.Slug != "" {
			catalog.HostModels = append(catalog.HostModels, model.Slug)
		}
	}
	if connection.Provider == codexProvider && len(catalog.Models) == 0 {
		// Codex's chat catalog does not enumerate the image tool's model IDs.
		// This is an integration catalog, not a claim of account-level entitlement.
		catalog.Source = "integration"
		catalog.Models = []string{"gpt-image-2", "gpt-image-1.5"}
	}
	s.writeImageModels(w, catalog)
}

func (s modelConnections) writeImageModels(w http.ResponseWriter, catalog imageModelCatalog) {
	slices.Sort(catalog.Models)
	catalog.Models = slices.Compact(catalog.Models)
	slices.Sort(catalog.HostModels)
	catalog.HostModels = slices.Compact(catalog.HostModels)
	w.Header().Set("Cache-Control", "no-store")
	proauth.WriteJSON(w, http.StatusOK, catalog)
}
