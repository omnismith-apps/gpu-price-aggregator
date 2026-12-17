package cli_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/cli"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/omni/omnitest"
)

func app(srv *omnitest.Server, extra map[string]string) (*cli.App, *bytes.Buffer, *bytes.Buffer) {
	var out, errb bytes.Buffer
	env := map[string]string{
		"OMNISMITH_BASE_URL":     srv.URL,
		"OMNISMITH_ACCESS_TOKEN": omnitest.Token,
		"OMNISMITH_PROJECT_ID":   omnitest.ProjectID,
	}
	for k, v := range extra {
		env[k] = v
	}
	return &cli.App{Version: "test", Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return env[k] }}, &out, &errb
}

func TestSchemaPlanApply(t *testing.T) {
	srv := omnitest.New()
	defer srv.Close()
	ctx := context.Background()

	a, out, errb := app(srv, nil)
	if code := a.Main(ctx, []string{"schema", "plan"}); code != cli.ExitPending {
		t.Fatalf("empty project: exit %d\n%s%s", code, out, errb)
	}
	if !strings.Contains(out.String(), "+ template compute_offer") {
		t.Fatalf("plan text:\n%s", out)
	}
	a, out, errb = app(srv, nil)
	if code := a.Main(ctx, []string{"schema", "apply"}); code != cli.ExitOK {
		t.Fatalf("apply: exit %d\n%s%s", code, out, errb)
	}
	a, out, errb = app(srv, nil)
	if code := a.Main(ctx, []string{"schema", "plan"}); code != cli.ExitOK || out.String() != "no changes\n" {
		t.Fatalf("after apply: exit %d\n%s%s", code, out, errb)
	}
}

func TestRun_StopsOnIncompleteSchema(t *testing.T) {
	srv := omnitest.New()
	defer srv.Close()
	a, out, errb := app(srv, map[string]string{"AGGREGATOR_SOURCES": "vultr"})
	if code := a.Main(context.Background(), []string{"run", "--once", "--dry-run"}); code != cli.ExitError {
		t.Fatalf("exit %d\n%s%s", code, out, errb)
	}
	if !strings.Contains(errb.String(), "schema apply") {
		t.Fatalf("stderr:\n%s", errb)
	}
	for _, r := range srv.Requests() {
		if r.Method != "GET" {
			t.Fatalf("run must write nothing before the schema is complete: %s %s", r.Method, r.Path)
		}
	}
}

func TestRun_NeedsOnceOrDaemon(t *testing.T) {
	srv := omnitest.New()
	defer srv.Close()
	a, _, errb := app(srv, map[string]string{"AGGREGATOR_SOURCES": "vultr"})
	if code := a.Main(context.Background(), []string{"run"}); code != cli.ExitError || !strings.Contains(errb.String(), "--once or --daemon") {
		t.Fatalf("exit %d: %s", code, errb)
	}
}

// A 503 from Omnismith is retried: one transient failure does not fail the command.
func TestSchemaPlan_RetriesTransientError(t *testing.T) {
	srv := omnitest.New()
	defer srv.Close()
	ctx := context.Background()
	a, _, _ := app(srv, nil)
	if code := a.Main(ctx, []string{"schema", "apply"}); code != cli.ExitOK {
		t.Fatalf("apply: exit %d", code)
	}
	srv.FailNext(omnitest.Fault{Method: "GET", PathPrefix: "/discovery/project-schema", Status: 503})
	a, out, errb := app(srv, nil)
	if code := a.Main(ctx, []string{"schema", "plan"}); code != cli.ExitOK {
		t.Fatalf("plan after one 503: exit %d\n%s%s", code, out, errb)
	}
}
