package events

// HealthCheckedPayload says that someone called GET /api/v1/health.
type HealthCheckedPayload struct {
	Version string `json:"version" doc:"Version of the minke-api binary"`
}
