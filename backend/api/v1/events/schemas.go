// Package events defines the public contract of the event stream.
package events

import "time"

// Envelope is a CloudEvents 1.0 event around the details in Data.
type Envelope[T any] struct {
	SpecVersion string    `json:"specversion" enum:"1.0" doc:"Version of CloudEvents"`
	ID          string    `json:"id" doc:"Unique to this event"`
	Source      string    `json:"source" doc:"The part of Minke that published it"`
	Type        string    `json:"type" doc:"What happened. The same as the name of the server-sent event"`
	Subject     string    `json:"subject" doc:"What it happened to"`
	Time        time.Time `json:"time" doc:"When it happened, in UTC"`
	Data        T         `json:"data" doc:"The details, which depend on the type"`
}
