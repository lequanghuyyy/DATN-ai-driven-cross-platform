// variantcheck is an offline diagnostic, not an HTTP service or approval command.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func run() error {
	input := flag.String("input", "", "local JSON rule batch")
	flag.Parse()
	if *input == "" {
		return fmt.Errorf("--input is required")
	}
	data, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	var batch onboarding.RuleBatch
	if err = json.Unmarshal(data, &batch); err != nil {
		return err
	}
	result, err := onboarding.CheckBatch(batch)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(result)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "rule input error:", err)
		os.Exit(2)
	}
}
