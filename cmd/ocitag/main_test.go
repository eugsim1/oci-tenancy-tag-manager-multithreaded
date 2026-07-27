package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunHelpVersionAndUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{"help"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "tenancy-wide OCI Compute") {
		t.Fatalf("unexpected help: %s", stdout.String())
	}
	stdout.Reset()
	if err := run(context.Background(), []string{"version"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(stdout.String()) != version {
		t.Fatalf("unexpected version: %q", stdout.String())
	}
	if err := run(context.Background(), []string{"unknown"}, &stdout, &stderr); err == nil {
		t.Fatal("expected unknown command error")
	}
}

func TestRunValidateDeliveredExamples(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{
		"validate",
		"--config", filepath.Join("..", "..", "config", "tagging.yaml"),
		"--groups", filepath.Join("..", "..", "groups", "*.example.yaml"),
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("validate failed: %v\nstderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "2 group file(s) valid") {
		t.Fatalf("unexpected output: %s", stdout.String())
	}
}

func TestParseRemovalsAndConfirmation(t *testing.T) {
	remove, err := parseRemovals(
		[]string{"Server.Governance.days_keep"},
		[]string{"temporary"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if remove.Defined[0].Namespace != "Server.Governance" ||
		remove.Defined[0].Key != "days_keep" ||
		remove.Freeform[0] != "temporary" {
		t.Fatalf("unexpected removal: %#v", remove)
	}
	if _, err := parseRemovals([]string{"missing-separator"}, nil); err == nil {
		t.Fatal("expected invalid defined tag error")
	}
	if err := confirmTenancy("ocid1.tenancy.a", "ocid1.tenancy.a"); err != nil {
		t.Fatal(err)
	}
	if err := confirmTenancy("ocid1.tenancy.a", "ocid1.tenancy.b"); err == nil {
		t.Fatal("expected confirmation mismatch")
	}
}
