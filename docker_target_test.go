package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDockerTargetLabelPrecedenceAndRedaction(t *testing.T) {
	cases := []struct{ name, context, host, override, want string }{
		{"active context", "remote-prod", "", "", "context: remote-prod"},
		{"host override", "default", "ssh://user@build.example", "", "host: ssh://build.example"},
		{"TLS host", "default", "tcp://build.example:2376", "", "host: tcp://build.example:2376"},
		{"context wins", "default", "ssh://ignored.example", "ci", "context: ci"},
		{"credentials hidden", "default", "ssh://user:secret@build.example/socket?token=secret#secret", "", "host: ssh://build.example/socket"},
		{"invalid host", "default", "%secret", "", "DOCKER_HOST override"},
		{"opaque host", "default", "tcp:user:secret@host", "", "DOCKER_HOST override"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := dockerTargetLabel(c.context, c.host, c.override); got != c.want {
				t.Fatalf("label=%q, want %q", got, c.want)
			}
		})
	}
}
func TestDockerIdentityLabelsHostOverrideAndRetainsDaemonIdentity(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "ssh://user@remote.example")
	f := fixtureDocker()
	d := Docker{f.run}
	label, id, err := d.identity(context.Background())
	if err != nil || label != "host: ssh://remote.example" || id != f.daemon {
		t.Fatal("host target label or daemon identity incorrect")
	}
	t.Setenv("DOCKER_CONTEXT", "preferred-context")
	label, id, err = d.identity(context.Background())
	if err != nil || label != "context: preferred-context" || id != f.daemon {
		t.Fatal("context precedence or daemon identity incorrect")
	}
}
func TestDockerRunnerPassesConnectionEnvironmentToCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture is a POSIX executable; target labeling and native builds are tested separately")
	}
	dir := t.TempDir()
	// This executable is a fixture, never a Docker client. Return only synthetic
	// connection values set below, without inspecting the rest of the environment.
	script := "#!/bin/sh\nprintf '%s\\n' \"$DOCKER_HOST\" \"$DOCKER_CONTEXT\" \"$DOCKER_TLS_VERIFY\" \"$DOCKER_CERT_PATH\"\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	values := []string{"ssh://test-user@fixture.invalid", "fixture-context", "1", filepath.Join(dir, "fixture certs")}
	for n, key := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH"} {
		t.Setenv(key, values[n])
	}
	for _, args := range [][]string{{"info", "--format", "{{.ID}}"}, {"image", "ls", "-a"}, {"container", "ls", "-a"}, {"buildx", "history", "ls"}} {
		out, err := runDocker(context.Background(), args...)
		if err != nil || strings.TrimSuffix(string(out), "\n") != strings.Join(values, "\n") {
			t.Fatal("Docker connection environment was not inherited")
		}
	}
}
