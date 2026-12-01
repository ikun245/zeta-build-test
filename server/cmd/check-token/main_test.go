package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunRejectsMissingInputs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		token string
		want  string
	}{
		{"missing token", []string{"-owner", "owner", "-repo", "repo"}, "", "GITHUB_TOKEN is required"},
		{"missing dispatch fields", []string{"-dispatch"}, "fake-token", "-dispatch requires"},
		{"dispatch fields without opt-in", []string{"-workflow", "android.yml"}, "fake-token", "require -dispatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			err := run(tc.args, tc.token, &output)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if strings.Contains(output.String(), tc.token) && tc.token != "" {
				t.Fatal("token leaked to output")
			}
		})
	}
}
