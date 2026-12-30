package query

import (
	"testing"

	"github.com/getSafiq/go-log-aggregator/internal/model"
)

func TestQueryDSLBooleanAndFields(t *testing.T) {
	expr, err := Parse(`level:error AND (service:auth OR service:billing) AND "connection refused" NOT retry`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	match := model.LogEntry{
		Level:   "error",
		Service: "billing",
		Message: "upstream dial failed: connection refused on port 5432",
	}
	if !expr.Eval(match) {
		t.Fatalf("expected entry to match DSL")
	}

	excluded := model.LogEntry{
		Level:   "error",
		Service: "billing",
		Message: "connection refused, scheduling retry",
	}
	if expr.Eval(excluded) {
		t.Fatalf("expected NOT retry to exclude entry")
	}

	wrongSvc := model.LogEntry{
		Level:   "error",
		Service: "search",
		Message: "connection refused",
	}
	if expr.Eval(wrongSvc) {
		t.Fatalf("expected wrong service to not match")
	}
}

func TestQueryDSLSyntaxErrors(t *testing.T) {
	bad := []string{
		`"unterminated phrase`,
		`(level:error AND service:auth`,
		`level:error AND`,
	}
	for _, q := range bad {
		if _, err := Parse(q); err == nil {
			t.Fatalf("expected parse error for %q", q)
		}
	}
}

func TestPrefixTerms(t *testing.T) {
	entry := model.LogEntry{
		Message: "slow TIMEOUT; timer expired",
		Fields:  map[string]string{"component": "AuthServer"},
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"Time*", true},
		{"timeout*", true},
		{"ime*", false},
		{"auth* NOT retry*", true},
		{"retry* OR auth*", true},
		{"NOT auth*", false},
		{"*", true},
		{`"time*"`, false},
		{"field.component:auth*", false},
	} {
		expr, err := Parse(tc.input)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.input, err)
		}
		if got := expr.Eval(entry); got != tc.want {
			t.Errorf("Eval(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}
