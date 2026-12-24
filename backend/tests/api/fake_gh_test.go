package api

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// fakeGHVariable makes the test binary act as GitHub's CLI. It names the file that holds
// what GitHub has.
const fakeGHVariable = "FAKE_GH"

// fakeGitHub is that file. A test changes it as people on GitHub would.
type fakeGitHub struct {
	SignedOut bool     `json:"signedOut"`
	Review    fields   `json:"review"` // As GraphQL returns it. Nil when there is none.
	Head      string   `json:"head"`   // What a new code review is at.
	Requests  []fields `json:"requests"`
}

func readGitHub(path string) (hub fakeGitHub) {
	content, err := os.ReadFile(path) //nolint:gosec // Of the test.
	if err == nil {
		err = json.Unmarshal(content, &hub)
	}
	if err != nil && !os.IsNotExist(err) {
		panic(err)
	}
	return hub
}

func (hub fakeGitHub) write(path string) {
	content, err := json.Marshal(hub)
	if err != nil {
		panic(err)
	}
	// In one step, as another gh may read it now.
	next := fmt.Sprintf("%s.%d", path, os.Getpid())
	if err := os.WriteFile(next, content, 0o600); err != nil {
		panic(err)
	}
	if err := os.Rename(next, path); err != nil {
		panic(err)
	}
}

func runFakeGH() {
	path, args := os.Getenv(fakeGHVariable), strings.Join(os.Args[1:], " ")
	hub := readGitHub(path)
	if hub.SignedOut {
		os.Exit(4)
	}
	if strings.Contains(args, "/logs") {
		fmt.Println("2026-01-01T10:00:00.1Z \x1b[31mexpected 1, got 2\x1b[0m")
		return
	}
	input := fields{}
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil && err != io.EOF {
		panic(err)
	}
	answer := any(fields{})
	switch {
	case strings.HasPrefix(args, "api graphql"):
		repository := fields{"isFork": false}
		if query, _ := input["query"].(string); strings.Contains(query, "viewer") {
			repository["pullRequest"] = hub.Review
		} else {
			nodes := []fields{}
			if hub.Review != nil {
				nodes = append(nodes, hub.Review)
			}
			repository["b0"] = fields{"nodes": nodes}
			if strings.Contains(query, "n0:") {
				repository["n0"] = hub.Review
			}
		}
		answer = fields{"data": fields{"viewer": fields{"login": "me"}, "rateLimit": fields{"remaining": 5000}, "repository": repository}}
	case strings.Contains(args, "POST repos/acme/app/pulls "):
		hub.Review = fields{
			"number": 12, "title": input["title"], "url": "https://github.com/acme/app/pull/12", "isDraft": input["draft"], "state": "OPEN",
			"baseRefName": input["base"], "headRefOid": hub.Head,
		}
		answer = fields{"number": 12}
	case strings.Contains(args, "PATCH repos/acme/app/pulls/12 "):
		hub.Review["baseRefName"] = input["base"]
	}
	if !strings.HasPrefix(args, "api graphql") {
		hub.Requests = append(hub.Requests, input)
		hub.write(path)
	}
	if err := json.NewEncoder(os.Stdout).Encode(answer); err != nil {
		panic(err)
	}
}
