// Command export-openapi prints the OpenAPI document of the API.
package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/cgund98/minke/backend/internal/bootstrap"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi"
)

func main() {
	// The version is fixed so that a release does not change the document.
	router := bootstrap.NewRouter(httpapi.Options{Logger: slog.New(slog.DiscardHandler), Version: "v1"}, bootstrap.Services{})

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(router.API().OpenAPI()); err != nil {
		fmt.Fprintln(os.Stderr, "export-openapi:", err)
		os.Exit(1)
	}
}
