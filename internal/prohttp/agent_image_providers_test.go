package prohttp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestAgentImageProvidersAndTool(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	encodedPNG := base64.StdEncoding.EncodeToString(pngData.Bytes())
	for _, provider := range []string{"google", "openai", "codex-auto"} {
		t.Run(provider, func(t *testing.T) {
			root := t.TempDir()
			store, err := storage.NewStore(filepath.Join(root, "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			db := store.DB()
			if err = db.AutoMigrate(&ModelConnection{}); err != nil {
				t.Fatal(err)
			}
			service := modelConnections{db: db, dataRoot: root, oauth: &modelOAuth{}}
			connection := ModelConnection{Name: "Synthetic", BaseURL: "https://images.example.test/v1"}
			if provider == "google" {
				connection.BaseURL = "https://generativelanguage.googleapis.com/v1beta/openai"
			}
			if provider == "codex-auto" {
				connection.Provider = codexProvider
				if err = service.saveProviderTokens(t.Context(), &connection, providerTokens{Access: "synthetic", Expiry: time.Now().Add(time.Hour)}); err != nil {
					t.Fatal(err)
				}
			} else {
				connection.APIKey, err = service.encryptAPIKey("synthetic-key")
				if err != nil {
					t.Fatal(err)
				}
				if err = db.Create(&connection).Error; err != nil {
					t.Fatal(err)
				}
			}
			project := models.Project{Name: "Synthetic images"}
			if err = store.CreateProject(t.Context(), &project); err != nil {
				t.Fatal(err)
			}
			state, err := readAgentState(models.InitialAgentWorkspace(project))
			if err != nil {
				t.Fatal(err)
			}
			settings := &models.AgentImageSettings{Enabled: true, Connection: fmt.Sprint(connection.ID), Model: "synthetic-image"}
			state.Agents[0].Settings.Images = settings
			state.Agents[0].Settings.APIModel = "unrelated-text-model"
			save := func() {
				encoded, _ := json.Marshal(state)
				if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(encoded)).Error; err != nil {
					t.Fatal(err)
				}
			}
			save()
			calls := 0
			textRounds := 0
			service.client = &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				out := httptest.NewRecorder()
				if provider == "codex-auto" && r.Method == http.MethodGet {
					out.WriteString(`{"models":[{"slug":"synthetic-host","is_default":true}]}`)
					return out.Result(), nil
				}
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if r.URL.Path == "/v1/chat/completions" {
					textRounds++
					out.Header().Set("Content-Type", "text/event-stream")
					if textRounds == 1 {
						definitions, _ := json.Marshal(payload["tools"])
						if !strings.Contains(string(definitions), "generate_image") {
							t.Fatal("main model did not receive image tool")
						}
						out.WriteString(`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"image-call","function":{"name":"generate_image","arguments":"{\"prompt\":\"Synthetic picture\"}"}}]},"finish_reason":"tool_calls"}]}` + "\n\n")
					} else {
						messages := payload["messages"].([]any)
						last := messages[len(messages)-1].(map[string]any)
						var result map[string]string
						if last["role"] != "tool" || json.Unmarshal([]byte(last["content"].(string)), &result) != nil || result["status"] != "completed" {
							t.Fatal("image tool result not returned to main model")
						}
						if strings.Contains(last["content"].(string), encodedPNG) {
							t.Fatal("PNG bytes sent to text model")
						}
						event, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": result["markdown"]}, "finish_reason": "stop"}}})
						fmt.Fprintf(out, "data: %s\n\n", event)
					}
					return out.Result(), nil
				}
				if payload["model"] == "unrelated-text-model" {
					t.Fatal("text model leaked into image request")
				}
				switch provider {
				case "google":
					if r.URL.Path != "/v1beta/interactions" || r.Header.Get("x-goog-api-key") != "synthetic-key" || r.Header.Get("Authorization") != "" || payload["store"] != false {
						t.Fatalf("invalid Google request: %s", r.URL.Path)
					}
					input := payload["input"].([]any)
					if len(input) != 2 || input[1].(map[string]any)["data"] != encodedPNG {
						t.Fatal("reference image missing")
					}
					fmt.Fprintf(out, `{"status":"completed","steps":[{"type":"model_output","content":[{"type":"image","data":%q}]}],"usage":{"total_tokens":17}}`, encodedPNG)
				case "openai":
					if r.URL.Path != "/v1/images/generations" || r.Header.Get("Authorization") != "Bearer synthetic-key" || payload["model"] != "synthetic-image" {
						t.Fatal("invalid Images API request")
					}
					fmt.Fprintf(out, `{"data":[{"b64_json":%q}],"usage":{"total_tokens":17}}`, encodedPNG)
				case "codex-auto":
					if payload["model"] != "synthetic-host" {
						t.Fatal("automatic host not selected")
					}
					fmt.Fprintf(out, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"image_generation_call\",\"result\":%q}]}}\n\n", encodedPNG)
				}
				return out.Result(), nil
			})}
			input := modelChatInput{ProjectID: project.ID, AgentID: "main", AgentSettings: state.Agents[0].Settings}
			args := json.RawMessage(`{"prompt":"Synthetic picture"}`)
			if provider == "google" {
				input.Messages = []modelChatMessage{{Role: "user", Content: "Edit", Images: []string{"data:image/png;base64," + encodedPNG}}}
				args = json.RawMessage(`{"prompt":"Synthetic edit","reference_images":[0]}`)
			}
			tool := service.imageTool(input)
			if tool == nil {
				t.Fatal("image tool missing")
			}
			result, err := tool.Call(t.Context(), args)
			if err != nil {
				t.Fatal(err)
			}
			output := result.(map[string]string)
			if strings.Contains(output["markdown"], encodedPNG) || !strings.Contains(output["markdown"], output["url"]) {
				t.Fatal("tool result must contain artifact URL, not image bytes")
			}
			request := httptest.NewRequest("GET", output["url"], nil)
			request.SetPathValue("projectID", fmt.Sprint(project.ID))
			request.SetPathValue("agentID", "main")
			request.SetPathValue("imageID", filepath.Base(output["url"]))
			response := httptest.NewRecorder()
			service.agentImageArtifact(response, request)
			if response.Code != 200 || !bytes.Equal(response.Body.Bytes(), pngData.Bytes()) {
				t.Fatalf("artifact not readable: %d", response.Code)
			}
			request.SetPathValue("imageID", "../../outside")
			response = httptest.NewRecorder()
			service.agentImageArtifact(response, request)
			if response.Code != 404 {
				t.Fatal("invalid artifact path accepted")
			}
			if provider == "openai" {
				input.Model = "unrelated-text-model"
				input.NoDelegation, input.DirectAgent = true, true
				input.Messages = []modelChatMessage{{Role: "user", Content: "Draw a synthetic picture"}}
				run, err := service.startAgentRun(t.Context(), input)
				if err != nil {
					t.Fatal(err)
				}
				response := httptest.NewRecorder()
				if !service.runAgentTools(response, httptest.NewRequest("POST", "/", nil), ModelConnection{BaseURL: "https://text.example.test/v1"}, input, &run) || textRounds != 2 || !strings.Contains(response.Body.String(), "Generated image") {
					t.Fatalf("main model image tool cycle failed: rounds=%d response=%s", textRounds, response.Body)
				}
			}
			settings.Enabled = false
			save()
			previous := calls
			if _, err = tool.Call(t.Context(), args); err == nil || calls != previous {
				t.Fatal("disabled generation reached provider")
			}
			if service.imageTool(modelChatInput{}) != nil {
				t.Fatal("disabled agent received image tool")
			}
		})
	}
}

func TestOpenAIImageReferenceMultipartAndErrors(t *testing.T) {
	var fixture bytes.Buffer
	_ = png.Encode(&fixture, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	encoded := base64.StdEncoding.EncodeToString(fixture.Bytes())
	service := modelConnections{client: &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/images/edits" || r.ParseMultipartForm(1<<20) != nil {
			t.Fatal("edit must use multipart")
		}
		file, _, err := r.FormFile("image[]")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		data, _ := io.ReadAll(file)
		if !bytes.Equal(data, fixture.Bytes()) || r.FormValue("model") != "fixture-image" {
			t.Fatal("reference bytes or model lost")
		}
		out := httptest.NewRecorder()
		fmt.Fprintf(out, `{"data":[{"b64_json":%q}]}`, encoded)
		return out.Result(), nil
	})}}
	png, _, _, err := service.openAIImage(t.Context(), ModelConnection{BaseURL: "https://example.test/v1"}, "fixture-image", "", "edit", "1024x1024", []string{"data:image/png;base64," + encoded})
	if err != nil || !bytes.Equal(png, fixture.Bytes()) {
		t.Fatalf("edit failed: %v", err)
	}
	if _, err = decodeGeneratedImage(base64.StdEncoding.EncodeToString([]byte("invalid"))); err == nil {
		t.Fatal("invalid provider image accepted")
	}
}
