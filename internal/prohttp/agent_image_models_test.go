package prohttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestImageModelCatalogs(t *testing.T) {
	for _, provider := range []string{"google", "api", "codex"} {
		t.Run(provider, func(t *testing.T) {
			root := t.TempDir()
			store, err := storage.NewStore(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			s := modelConnections{db: store.DB(), dataRoot: root, oauth: &modelOAuth{}}
			if err := s.db.AutoMigrate(&ModelConnection{}); err != nil {
				t.Fatal(err)
			}
			connection := ModelConnection{Name: "Synthetic", BaseURL: "https://example.test/v1"}
			if provider == "google" {
				connection.BaseURL = "https://generativelanguage.googleapis.com/v1beta/openai"
			}
			if provider == "codex" {
				connection.Provider = codexProvider
				err = s.saveProviderTokens(t.Context(), &connection, providerTokens{Access: "synthetic-oauth", Expiry: time.Now().Add(time.Hour)})
			} else {
				connection.APIKey, err = s.encryptAPIKey("synthetic-key")
				if err == nil {
					err = s.db.Create(&connection).Error
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			s.client = &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				out := httptest.NewRecorder()
				if provider == "google" {
					if r.URL.Path != "/v1beta/models" || r.Header.Get("x-goog-api-key") != "synthetic-key" || r.Header.Get("Authorization") != "" {
						t.Fatal("incorrect native Google discovery")
					}
					if calls == 1 {
						out.WriteString(`{"models":[{"name":"models/gemini-text"},{"name":"models/gemini-nano-banana-test"}],"nextPageToken":"next & page"}`)
					} else {
						if r.URL.Query().Get("pageToken") != "next & page" {
							t.Fatal("pagination token not escaped")
						}
						out.WriteString(`{"models":[{"name":"models/gemini-test-image"},{"name":"models/gemini-nano-banana-test"}]}`)
					}
				} else if provider == "api" {
					if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer synthetic-key" {
						t.Fatal("incorrect API discovery")
					}
					out.WriteString(`{"data":[{"id":"gpt-text"},{"id":"vision","architecture":{"input_modalities":["image"],"output_modalities":["text"]}},{"id":"gpt-image-test"},{"id":"gpt-image-test"},{"id":"other-company/custom-generator","architecture":{"output_modalities":["image"]}},{"id":"custom-image-tool","capabilities":{"image_generation":true}}]}`)
				} else {
					out.WriteString(`{"models":[{"slug":"synthetic-host"}]}`)
				}
				return out.Result(), nil
			})}
			request := httptest.NewRequest("GET", "/", nil)
			request.SetPathValue("id", fmt.Sprint(connection.ID))
			response := httptest.NewRecorder()
			s.imageModels(response, request)
			var catalog imageModelCatalog
			if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &catalog) != nil {
				t.Fatalf("catalog failed: %d %s", response.Code, response.Body)
			}
			expected := map[string][]string{"google": {"gemini-nano-banana-test", "gemini-test-image"}, "api": {"custom-image-tool", "gpt-image-test", "other-company/custom-generator"}, "codex": {"gpt-image-1.5", "gpt-image-2"}}[provider]
			if !slices.Equal(catalog.Models, expected) {
				t.Fatalf("unexpected models: %v", catalog.Models)
			}
			if provider == "codex" && (catalog.Source != "integration" || !slices.Equal(catalog.HostModels, []string{"synthetic-host"})) {
				t.Fatal("Codex source or host models missing")
			}
			if provider != "codex" && catalog.Source != "provider" {
				t.Fatal("provider models must not fall back to static suggestions")
			}
			// Errors must never turn into a fabricated list or expose upstream secrets.
			s.client = &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
				out := httptest.NewRecorder()
				out.WriteHeader(401)
				out.WriteString("synthetic-private-error")
				return out.Result(), nil
			})}
			response = httptest.NewRecorder()
			s.imageModels(response, request)
			if response.Code != 502 || strings.Contains(response.Body.String(), "synthetic-private-error") {
				t.Fatal("catalog error not safely reported")
			}
		})
	}
}

func TestImageModelCapabilityFilter(t *testing.T) {
	for _, test := range []struct {
		model  imageCatalogModel
		google bool
		want   string
	}{
		{imageCatalogModel{ID: "gpt-text-vision"}, false, ""},
		{imageCatalogModel{ID: "image-embedding"}, false, ""},
		{imageCatalogModel{ID: "future-generator", OutputModalities: []string{"text", "image"}}, false, "future-generator"},
		{imageCatalogModel{Name: "models/gemini-future-image"}, true, "gemini-future-image"},
	} {
		if got := test.model.imageID(test.google); got != test.want {
			t.Errorf("imageID=%q want %q", got, test.want)
		}
	}
}
