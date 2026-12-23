package events

// HealthChecked says that someone called GET /api/v1/health.
type HealthChecked struct {
	Version string `json:"version" doc:"Version of the minke-api binary"`
}
