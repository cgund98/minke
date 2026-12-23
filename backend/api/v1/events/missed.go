//nolint:revive // The names have to be unique across the API, not only in this package.
package events

// EventsMissedPayload says that this client read too slowly, and events were dropped. It
// has to get again whatever it shows.
type EventsMissedPayload struct{}
