package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		wantCode     int
		wantOutParts []string
		wantErrParts []string
	}{
		{
			name:         "default status",
			args:         nil,
			wantCode:     0,
			wantOutParts: []string{"netweave-receiver", "v0.1.0-dev", "not yet implemented"},
		},
		{
			name:         "version long flag",
			args:         []string{"--version"},
			wantCode:     0,
			wantOutParts: []string{"netweave-receiver v0.1.0-dev"},
		},
		{
			name:         "version short flag",
			args:         []string{"-v"},
			wantCode:     0,
			wantOutParts: []string{"netweave-receiver v0.1.0-dev"},
		},
		{
			name:         "help flag",
			args:         []string{"--help"},
			wantCode:     0,
			wantOutParts: []string{"Usage: netweave-receiver", "scaffold only"},
		},
		{
			name:         "unknown flag",
			args:         []string{"--bogus"},
			wantCode:     2,
			wantErrParts: []string{"flag provided but not defined"},
		},
		{
			name:         "unexpected positional arg",
			args:         []string{"extra"},
			wantCode:     2,
			wantErrParts: []string{"unexpected argument: extra"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			got := run(tc.args, &out, &errBuf)
			if got != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stdout=%q stderr=%q)", got, tc.wantCode, out.String(), errBuf.String())
			}
			for _, part := range tc.wantOutParts {
				if !strings.Contains(out.String(), part) {
					t.Errorf("stdout %q missing %q", out.String(), part)
				}
			}
			for _, part := range tc.wantErrParts {
				if !strings.Contains(errBuf.String(), part) {
					t.Errorf("stderr %q missing %q", errBuf.String(), part)
				}
			}
			if tc.wantCode != 0 && out.Len() != 0 {
				t.Errorf("expected empty stdout on error exit %d, got %q", tc.wantCode, out.String())
			}
			if tc.name == "help flag" && errBuf.Len() != 0 {
				t.Errorf("expected empty stderr on --help, got %q", errBuf.String())
			}
			if tc.name == "unknown flag" && !strings.Contains(errBuf.String(), "Usage: netweave-receiver") {
				t.Errorf("expected usage on stderr for unknown flag, got %q", errBuf.String())
			}
		})
	}
}
