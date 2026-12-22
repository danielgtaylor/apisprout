package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var localServerTests = []struct {
	name string
	in   []string
	out  []string
}{
	{
		"No servers",
		[]string{},
		[]string{},
	},
	{
		"Same path",
		[]string{
			"https://api.example.com/v1",
			"https://beta.api.example.com/v1",
		},
		[]string{
			"https://api.example.com/v1",
			"https://beta.api.example.com/v1",
			"http://localhost:8000/v1",
		},
	},
	{
		"Includes localhost already",
		[]string{
			"https://api.example.com/v1",
			"http://localhost:8000/v1",
		},
		[]string{
			"https://api.example.com/v1",
			"http://localhost:8000/v1",
		},
	},
	{
		"Invalid URL",
		[]string{
			"http://192.168.0.%31/",
		},
		[]string{},
	},
}

func TestAddLocalServers(t *testing.T) {
	viper.SetDefault("port", 8000)
	for _, tt := range localServerTests {
		t.Run(tt.name, func(t *testing.T) {
			servers := make([]*openapi3.Server, len(tt.in))
			for i, u := range tt.in {
				servers[i] = &openapi3.Server{
					URL: u,
				}
			}

			s := &openapi3.Swagger{
				Servers: servers,
			}

			err := addLocalServers(s)
			if len(tt.in) > 0 && len(tt.out) == 0 {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)

			results := make([]string, 0, len(tt.out))
			for _, server := range s.Servers {
				results = append(results, server.URL)
			}

			assert.Equal(t, tt.out, results)
		})
	}
}

func TestParsePreferHeader(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   map[string]string
	}{
		{
			name:   "Single",
			header: "status=200",
			want: map[string]string{
				"status": "200",
			},
		},
		{
			name:   "Single Quotes",
			header: "status=\"200\"",
			want: map[string]string{
				"status": "200",
			},
		},
		{
			name:   "Single Quotes Space",
			header: "example=\"in progress\"",
			want: map[string]string{
				"example": "in progress",
			},
		},
		{
			name:   "Multiple Semicolon",
			header: "status=200;example=complete",
			want: map[string]string{
				"status":  "200",
				"example": "complete",
			},
		},
		{
			name:   "Multiple Semi Space",
			header: "status=200; example=complete",
			want: map[string]string{
				"status":  "200",
				"example": "complete",
			},
		},
		{
			name:   "Multiple Comma",
			header: "status=200,example=complete",
			want: map[string]string{
				"status":  "200",
				"example": "complete",
			},
		},
		{
			name:   "Multiple Comma Space",
			header: "status=200, example=complete",
			want: map[string]string{
				"status":  "200",
				"example": "complete",
			},
		},
		{
			name:   "Mixed Pairs",
			header: "example=complete; foo, status=\"200\",",
			want: map[string]string{
				"example": "complete",
				"foo":     "",
				"status":  "200",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parsePreferHeader(tt.header); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parsePreferHeader() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMediaTypes(t *testing.T) {
	const schema = `{
		"paths": {
			"/test": {
				"get": {
					"summary": "Test",
					"responses": {
						"200": {
							"content": {
								"%s": {
									"schema": {
										type": "boolean",
										"example": true
									}
								}
							}
						}
					}
				}
			}
		}
	}`

	tests := []struct {
		MediaType  string
		StatusCode int
	}{
		{
			MediaType:  "application/json",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "application/vnd.test-api+json",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "application/yaml",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "application/x-yaml",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "application/vnd.test-api+yaml",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "text/yaml",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "text/x-yaml",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "text/vnd.test-api+yaml",
			StatusCode: http.StatusOK,
		},
		{
			MediaType:  "text/vnd.test-api+xml",
			StatusCode: http.StatusInternalServerError,
		},
		{
			MediaType:  "application/json-with-extensions",
			StatusCode: http.StatusInternalServerError,
		},
	}
	for _, test := range tests {
		t.Run(test.MediaType, func(t *testing.T) {
			_, router, err := load("file:///swagger.json", []byte(fmt.Sprintf(schema, test.MediaType)))
			require.NoError(t, err)
			require.NotNil(t, router)

			rr := NewRefreshableRouter()
			rr.Set(router)

			req, err := http.NewRequest("GET", "/test", nil)
			require.NoError(t, err)

			resp := httptest.NewRecorder()
			handler(rr).ServeHTTP(resp, req)

			assert.Equal(t, test.StatusCode, resp.Code)
		})
	}
}

func TestResponseOrder(t *testing.T) {
	_, router, err := load("file:///swagger.json", []byte(`{
		"openapi": "3.0.0",
		"info": {"title": "Test", "version": "1.0"},
		"paths": {
			"/items": {
				"put": {
					"responses": {
						"404": {"description": "Not found"},
						"204": {"description": "No change"},
						"201": {"description": "Created", "content": {"application/json": {"example": {"id": 2}}}},
						"200": {"description": "Updated", "content": {
							"application/yaml": {"example": {"id": 1}},
							"application/json": {"example": {"id": 1}}
						}}
					}
				},
				"delete": {
					"responses": {
						"409": {"description": "In use"},
						"404": {"description": "Not found"},
						"default": {"description": "Deleted"}
					}
				},
				"post": {
					"responses": {
						"409": {"description": "In use"},
						"404": {"description": "Not found"}
					}
				},
				"patch": {
					"responses": {
						"101": {"description": "Switching"},
						"2XX": {"description": "Patched", "content": {
							"application/csv": {"schema": {"$ref": "#/components/schemas/A"}},
							"application/json": {"schema": {"$ref": "#/components/schemas/Pair"}}
						}},
						"default": {"description": "Failed"}
					}
				}
			}
		},
		"components": {
			"schemas": {
				"Pair": {"type": "object", "properties": {
					"x": {"$ref": "#/components/schemas/A"},
					"y": {"$ref": "#/components/schemas/B"}
				}},
				"A": {"type": "object", "properties": {"b": {"$ref": "#/components/schemas/B"}}},
				"B": {"type": "object", "properties": {"a": {"$ref": "#/components/schemas/A"}}}
			}
		}
	}`))
	require.NoError(t, err)

	rr := NewRefreshableRouter()
	rr.Set(router)

	tests := []struct {
		method, accept, mediatype string
		status                    int
		body                      string
	}{
		{"PUT", "", "application/json", http.StatusOK, `{"id": 1}`},
		{"PUT", "application/yaml", "application/yaml", http.StatusOK, ""},
		{"DELETE", "", "", http.StatusOK, ""},
		{"POST", "", "", http.StatusNotFound, ""},
		{"PATCH", "", "application/json", http.StatusOK, `{"x": {"b": {}}, "y": {}}`},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.accept, func(t *testing.T) {
			// The order of a map is random, so one request proves nothing.
			for i := 0; i < 50; i++ {
				req, err := http.NewRequest(tt.method, "/items", nil)
				require.NoError(t, err)
				if tt.accept != "" {
					req.Header.Set("Accept", tt.accept)
				}

				resp := httptest.NewRecorder()
				handler(rr).ServeHTTP(resp, req)

				require.Equal(t, tt.status, resp.Code)
				require.Equal(t, tt.mediatype, resp.Header().Get("Content-Type"))
				if tt.body != "" {
					require.JSONEq(t, tt.body, resp.Body.String())
				}
			}
		})
	}
}
