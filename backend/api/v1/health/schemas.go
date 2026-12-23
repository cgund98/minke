// Package health defines the public contract of the health endpoint.
package health

// Health describes the running API.
type Health struct {
	Status  string `json:"status" enum:"ok" doc:"Always ok when the API can answer"`
	Version string `json:"version" doc:"Version of the minke-api binary"`
}

// GetOutput is the response of GET /api/v1/health.
type GetOutput struct {
	Body Health
}
