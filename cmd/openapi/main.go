package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	apihttp "github.com/GA-MO/go-template/internal/http"
)

func main() {
	out := flag.String("o", "api/openapi.yaml", "file to write the OpenAPI spec to")
	check := flag.Bool("check", false, "fail if the file differs from the spec the code produces")
	flag.Parse()
	if err := run(*out, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string, check bool) error {
	spec, err := apihttp.SpecYAML()
	if err != nil {
		return err
	}
	if !check {
		return os.WriteFile(path, spec, 0o644)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w. Run: make openapi", path, err)
	}
	if !bytes.Equal(current, spec) {
		return fmt.Errorf("%s does not match the API in internal/http. Run: make openapi, then commit the file", path)
	}
	return nil
}
