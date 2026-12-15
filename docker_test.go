package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeDocker struct {
	images        []Image
	containers    []Container
	daemon        string
	active        bool
	unknownBuilds bool
	unknownImages bool
	mutations     [][]string
}

func fixtureDocker() *fakeDocker {
	return &fakeDocker{daemon: "daemon-original", images: []Image{{ID: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Tags: []string{"example/dev:old", "example/dev:alias"}, Created: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Size: 123}}}
}
func jsonLines[T any](xs []T) []byte {
	var out []string
	for _, x := range xs {
		b, _ := json.Marshal(x)
		out = append(out, string(b))
	}
	return []byte(strings.Join(out, "\n"))
}
func (f *fakeDocker) run(_ context.Context, args ...string) ([]byte, error) {
	prefix := strings.Join(args[:min(3, len(args))], " ")
	switch prefix {
	case "context show":
		return []byte("default\n"), nil
	case "info --format {{.ID}}":
		return []byte(f.daemon), nil
	case "image ls -a":
		if args[len(args)-1] == "dangling=true" {
			if f.unknownImages {
				return nil, fmt.Errorf("classification inaccessible")
			}
			var ids []string
			for _, i := range f.images {
				if len(i.Tags) == 0 && i.Kind != kindIntermediate && i.Kind != kindTopLevel {
					ids = append(ids, i.ID)
				}
			}
			return []byte(strings.Join(ids, "\n")), nil
		}
		var ids []string
		for _, i := range f.images {
			ids = append(ids, i.ID)
		}
		return []byte(strings.Join(ids, "\n")), nil
	case "image ls -q":
		if f.unknownImages {
			return nil, fmt.Errorf("classification inaccessible")
		}
		var ids []string
		for _, i := range f.images {
			if len(i.Tags) > 0 || i.Kind == kindTopLevel {
				ids = append(ids, i.ID)
			}
		}
		return []byte(strings.Join(ids, "\n")), nil
	case "image inspect --format":
		if args[3] == "{{.Id}}" {
			for _, i := range f.images {
				for _, tag := range i.Tags {
					if tag == args[4] {
						return []byte(i.ID), nil
					}
				}
			}
			return nil, fmt.Errorf("missing tag")
		}
		return jsonLines(f.images), nil
	case "container ls -a":
		var ids []string
		for _, c := range f.containers {
			ids = append(ids, c.ID)
		}
		return []byte(strings.Join(ids, "\n")), nil
	case "container inspect --format":
		return jsonLines(f.containers), nil
	case "buildx history ls":
		if f.unknownBuilds {
			return nil, fmt.Errorf("unsupported")
		}
		if f.active {
			return []byte(`{"status":"Running"}`), nil
		}
		return nil, nil
	case "image rm --no-prune":
		f.mutations = append(f.mutations, append([]string{}, args...))
		return []byte("Untagged: selected reference\n"), nil
	}
	return nil, fmt.Errorf("unexpected command %q", args)
}
func TestRemovalRevalidationAndExactTargets(t *testing.T) {
	for _, scenario := range []string{"one alias", "all aliases", "stopped container", "new alias", "daemon changed", "active build", "missing selected ref", "build status lost", "untagged", "intermediate"} {
		t.Run(scenario, func(t *testing.T) {
			f := fixtureDocker()
			f.active = scenario == "active build"
			d := Docker{f.run}
			original, err := d.Load(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			id := f.images[0].ID
			r := Removal{id, []string{"example/dev:old"}}
			wantMutation := false
			switch scenario {
			case "one alias":
				wantMutation = true
			case "all aliases":
				r.Refs = []string{"example/dev:old", "example/dev:alias"}
				wantMutation = true
			case "stopped container":
				f.containers = []Container{{"container-1", "/retained", id, "exited"}}
			case "new alias":
				f.images[0].Tags = append(f.images[0].Tags, "example/dev:new")
			case "daemon changed":
				f.daemon = "another-daemon"
			case "active build":
				if original.Builds != 1 {
					t.Fatal("missing build warning")
				}
				wantMutation = true
			case "missing selected ref":
				r.Refs = []string{"unselected:tag"}
			case "build status lost":
				f.unknownBuilds = true
				wantMutation = true
			case "untagged":
				f.images[0].Tags = nil
				original.Images[0].Tags = nil
				r.Refs = []string{id}
				wantMutation = true
			case "intermediate":
				f.images[0].Tags = nil
				f.images[0].Kind = kindIntermediate
				original.Images[0].Tags = nil
				r.Refs = []string{id}
			}
			results := d.Remove(context.Background(), original, []Removal{r})
			if len(results) != 1 {
				t.Fatalf("unexpected results %+v", results)
			}
			if results[0].OK != wantMutation || len(f.mutations) > 0 != wantMutation {
				t.Fatalf("unsafe or missing mutation: results=%+v commands=%v", results, f.mutations)
			}
			if wantMutation {
				want := append([]string{"image", "rm", "--no-prune"}, r.Refs...)
				if strings.Join(f.mutations[0], "|") != strings.Join(want, "|") {
					t.Fatalf("wrong removal targets: %v", f.mutations)
				}
			}
		})
	}
}

func TestDockerClassifiesIntermediatesWithoutGuessingCopyDependencies(t *testing.T) {
	f := fixtureDocker()
	base := f.images[0]
	for n, kind := range []imageKind{kindDangling, kindTopLevel, kindIntermediate} {
		i := base
		i.ID = fmt.Sprintf("sha256:classification-%d", n)
		i.Tags = nil
		i.Kind = kind
		f.images = append(f.images, i)
	}
	s, err := (Docker{f.run}).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.ImageWarning != "" {
		t.Fatal(s.ImageWarning)
	}
	if s.Images[0].Kind != kindTagged || s.Images[1].Kind != kindDangling || s.Images[2].Kind != kindTopLevel || s.Images[3].Kind != kindIntermediate {
		t.Fatalf("unexpected classifications: %+v", s.Images)
	}
	f.unknownImages = true
	s, err = (Docker{f.run}).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.ImageWarning == "" || s.Images[3].Kind != kindUnknown {
		t.Fatal("unavailable classification was guessed")
	}
}
func TestRowsKeepAliasesDistinctWithoutDuplicatingContentSize(t *testing.T) {
	f := fixtureDocker()
	s := Snapshot{Images: f.images}
	rows := rowsFor(s)
	if len(rows) != 2 || rows[0].Key == rows[1].Key {
		t.Fatal("aliases were collapsed")
	}
	if rows[0].Image.ID != rows[1].Image.ID {
		t.Fatal("aliases lost shared identity")
	}
	f.images[0].Tags = []string{"localhost:5000/project/dev:v1"}
	rows = rowsFor(Snapshot{Images: f.images})
	if rows[0].Repo != "localhost:5000/project/dev" || rows[0].Tag != "v1" {
		t.Fatal("registry port parsed as tag separator")
	}
}
func TestDeletionDoesNotTouchOtherSelectedGroupsAfterDaemonChange(t *testing.T) {
	f := fixtureDocker()
	d := Docker{f.run}
	s, _ := d.Load(context.Background())
	f.daemon = "changed"
	results := d.Remove(context.Background(), s, []Removal{{f.images[0].ID, []string{"example/dev:old"}}, {"sha256:other", []string{"another:tag"}}})
	if len(results) != 1 || len(f.mutations) != 0 {
		t.Fatal("daemon change did not stop batch")
	}
}

func TestTaggedRemovalInspectsOnlyReviewedImage(t *testing.T) {
	f := fixtureDocker()
	target := f.images[0]
	d := Docker{run: func(ctx context.Context, args ...string) ([]byte, error) {
		if args[0] == "buildx" {
			t.Fatal("unexpected per-image build check")
		}
		if args[0] == "image" && args[1] == "ls" {
			t.Fatal("tagged removal listed the entire image inventory")
		}
		if args[0] == "image" && args[1] == "inspect" && args[3] != "{{.Id}}" {
			if len(args) != 5 || args[4] != target.ID {
				t.Fatalf("unexpected inspect scope: %v", args)
			}
		}
		return f.run(ctx, args...)
	}}
	got := d.Remove(context.Background(), Snapshot{Daemon: f.daemon, Images: f.images}, []Removal{{target.ID, target.Tags[:1]}})
	if len(got) != 1 || !got[0].OK || len(f.mutations) != 1 {
		t.Fatalf("removal failed: %+v", got)
	}
}
