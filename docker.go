package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

type imageKind string

const (
	kindUnknown      imageKind = "unknown"
	kindTagged       imageKind = "tagged"
	kindTopLevel     imageKind = "top-level untagged"
	kindDangling     imageKind = "dangling"
	kindIntermediate imageKind = "intermediate"
)

type Image struct {
	ID      string    `json:"Id"`
	Tags    []string  `json:"RepoTags"`
	Digests []string  `json:"RepoDigests"`
	Created time.Time `json:"Created"`
	Size    int64     `json:"Size"`
	Kind    imageKind `json:"-"`
}
type Container struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Image  string `json:"Image"`
	Status string `json:"Status"`
}
type Snapshot struct {
	Context, Daemon string
	Images          []Image
	Containers      []Container
	Builds          int
	BuildWarning    string
	ImageWarning    string
	At              time.Time
}

func (d Docker) classifyImages(ctx context.Context, images []Image) string {
	for n := range images {
		images[n].Kind = kindUnknown
		if len(images[n].Tags) > 0 {
			images[n].Kind = kindTagged
		}
	}
	top, err := d.run(ctx, "image", "ls", "-q", "--no-trunc")
	if err != nil {
		return "Docker image/intermediate classification is unavailable."
	}
	leaves, err := d.run(ctx, "image", "ls", "-a", "-q", "--no-trunc", "--filter", "dangling=true")
	if err != nil {
		return "Docker dangling/intermediate classification is unavailable."
	}
	topIDs, leafIDs := map[string]bool{}, map[string]bool{}
	for _, id := range strings.Fields(string(top)) {
		topIDs[id] = true
	}
	for _, id := range strings.Fields(string(leaves)) {
		leafIDs[id] = true
	}
	for n := range images {
		i := &images[n]
		if len(i.Tags) > 0 {
			continue
		}
		switch {
		case leafIDs[i.ID]:
			i.Kind = kindDangling
		case topIDs[i.ID]:
			i.Kind = kindTopLevel
		case len(i.Digests) == 0:
			// Use Docker's own hidden-intermediate distinction, not shared layer
			// hashes. COPY --from dependencies and BuildKit cache ancestry cannot
			// be inferred from this classification and remain explicitly unknown.
			i.Kind = kindIntermediate
		}
	}
	return ""
}

type Row struct {
	Image               Image
	Repo, Tag, Ref, Key string
	Containers          []Container
}
type Removal struct {
	ID   string
	Refs []string
}
type Result struct {
	Label, Detail string
	OK            bool
}
type Backend interface {
	Load(context.Context) (Snapshot, error)
	Remove(context.Context, Snapshot, []Removal) []Result
}
type commandRunner func(context.Context, ...string) ([]byte, error)
type Docker struct{ run commandRunner }

func runDocker(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	out, err := cmd.CombinedOutput()
	if err != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("docker %s: %w", strings.Join(args[:min(3, len(args))], " "), ctx.Err())
	}
	if err != nil {
		return nil, fmt.Errorf("docker %s: %w: %s", strings.Join(args[:min(3, len(args))], " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func (d Docker) identity(ctx context.Context) (string, string, error) {
	name, err := d.run(ctx, "context", "show")
	if err != nil {
		return "", "", err
	}
	id, err := d.run(ctx, "info", "--format", "{{.ID}}")
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(string(id)) == "" {
		return "", "", fmt.Errorf("Docker daemon did not report an identity")
	}
	return dockerTargetLabel(strings.TrimSpace(string(name)), os.Getenv("DOCKER_HOST"), os.Getenv("DOCKER_CONTEXT")), strings.TrimSpace(string(id)), nil
}

func parseLines[T any](data []byte) ([]T, error) {
	var result []T
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var item T
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, fmt.Errorf("invalid Docker metadata: %w", err)
		}
		result = append(result, item)
	}
	return result, nil
}

func (d Docker) inspectImages(ctx context.Context) ([]Image, error) {
	out, err := d.run(ctx, "image", "ls", "-a", "-q", "--no-trunc")
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(string(out))
	seen := map[string]bool{}
	unique := []string{}
	for _, id := range ids {
		if !seen[id] {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	return d.inspectImageIDs(ctx, unique)
}

func (d Docker) inspectImageIDs(ctx context.Context, ids []string) ([]Image, error) {
	var images []Image
	// Batch metadata reads to support large daemons without hitting argv limits.
	for start := 0; start < len(ids); start += 100 {
		args := []string{"image", "inspect", "--format", `{"Id":{{json .Id}},"RepoTags":{{json .RepoTags}},"RepoDigests":{{json .RepoDigests}},"Created":{{json .Created}},"Size":{{.Size}}}`}
		out, err := d.run(ctx, append(args, ids[start:min(start+100, len(ids))]...)...)
		if err != nil {
			return nil, err
		}
		batch, e := parseLines[Image](out)
		if e != nil {
			return nil, e
		}
		images = append(images, batch...)
	}
	return images, nil
}
func (d Docker) inspectContainers(ctx context.Context) ([]Container, error) {
	out, err := d.run(ctx, "container", "ls", "-a", "-q", "--no-trunc")
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(string(out))
	var result []Container
	for start := 0; start < len(ids); start += 100 {
		args := []string{"container", "inspect", "--format", `{"Id":{{json .Id}},"Name":{{json .Name}},"Image":{{json .Image}},"Status":{{json .State.Status}}}`}
		out, err = d.run(ctx, append(args, ids[start:min(start+100, len(ids))]...)...)
		if err != nil {
			return nil, err
		}
		x, e := parseLines[Container](out)
		if e != nil {
			return nil, e
		}
		result = append(result, x...)
	}
	return result, nil
}
func (d Docker) buildStatus(ctx context.Context) (int, string) {
	out, err := d.run(ctx, "buildx", "history", "ls", "--format", "json", "--no-trunc")
	if err != nil {
		return 0, "Build status unavailable (buildx history unsupported or inaccessible)."
	}
	x, err := parseLines[struct {
		Status string `json:"status"`
	}](out)
	if err != nil {
		return 0, "Build status unavailable (unrecognized response)."
	}
	n := 0
	for _, r := range x {
		if strings.EqualFold(r.Status, "running") {
			n++
		}
	}
	return n, ""
}
func (d Docker) Load(ctx context.Context) (Snapshot, error) {
	return d.loadInventory(ctx, "")
}

// Revalidate only the reviewed image during removal. Container references,
// daemon identity and builder status are live checks for every image.
func (d Docker) loadInventory(ctx context.Context, target string) (Snapshot, error) {
	s := Snapshot{At: time.Now()}
	var err error
	s.Context, s.Daemon, err = d.identity(ctx)
	if err != nil {
		return s, err
	}
	if target == "" {
		s.Images, err = d.inspectImages(ctx)
	} else {
		s.Images, err = d.inspectImageIDs(ctx, []string{target})
	}
	if err != nil {
		return s, err
	}
	if target == "" || len(s.Images) != 1 || len(s.Images[0].Tags) == 0 {
		s.ImageWarning = d.classifyImages(ctx, s.Images)
	}
	s.Containers, err = d.inspectContainers(ctx)
	if err != nil {
		return s, err
	}
	s.Builds, s.BuildWarning = d.buildStatus(ctx)
	return s, nil
}
func equalStrings(a, b []string) bool {
	a = append([]string{}, a...)
	b = append([]string{}, b...)
	sort.Strings(a)
	sort.Strings(b)
	return strings.Join(a, "\x00") == strings.Join(b, "\x00")
}
func imageMap(images []Image) map[string]Image {
	m := map[string]Image{}
	for _, i := range images {
		m[i.ID] = i
	}
	return m
}

func (d Docker) Remove(ctx context.Context, original Snapshot, selected []Removal) []Result {
	var results []Result
	before := imageMap(original.Images)
images:
	for _, r := range selected {
		label := shortID(r.ID)
		fail := func(s string) { results = append(results, Result{label, s, false}) }
		// Re-read identity, every alias, and stopped containers immediately before
		// each mutation. Docker has no atomic conditional-delete endpoint; never
		// use force to bypass a conflict that appeared after this check.
		fresh, err := d.loadInventory(ctx, r.ID)
		if err != nil {
			fail("Skipped: " + err.Error())
			continue
		}
		if fresh.Daemon != original.Daemon {
			fail("Skipped: Docker daemon changed.")
			break
		}
		if fresh.Builds > 0 {
			fail("Skipped: a build is running on the configured builder.")
			continue
		}
		if fresh.BuildWarning != "" && original.BuildWarning == "" {
			fail("Skipped: build status became unavailable. Refresh and review again.")
			continue
		}
		i, ok := imageMap(fresh.Images)[r.ID]
		if !ok {
			fail("Skipped: image no longer exists.")
			continue
		}
		if i.Kind == kindIntermediate {
			fail("Skipped: Docker identifies this image as a build intermediate.")
			continue
		}
		old, ok := before[r.ID]
		if !ok || !equalStrings(i.Tags, old.Tags) || !equalStrings(i.Digests, old.Digests) {
			fail("Skipped: tags or digests changed. Refresh and select again.")
			continue
		}
		used := false
		for _, c := range fresh.Containers {
			if c.Image == r.ID {
				used = true
			}
		}
		if used {
			fail("Skipped: a running or stopped container references this image.")
			continue
		}
		if len(r.Refs) == 0 {
			fail("Skipped: no exact removal target.")
			continue
		}
		valid := true
		for _, ref := range r.Refs {
			found := false
			for _, tag := range i.Tags {
				if tag == ref {
					found = true
				}
			}
			if len(i.Tags) == 0 && ref == i.ID {
				found = true
			}
			if !found {
				valid = false
			}
		}
		if !valid {
			fail("Skipped: selection no longer matches image aliases.")
			continue
		}
		if len(i.Tags) > 0 {
			for _, ref := range r.Refs {
				out, e := d.run(ctx, "image", "inspect", "--format", "{{.Id}}", ref)
				if e != nil {
					fail("Skipped: " + e.Error())
					continue images
				}
				if strings.TrimSpace(string(out)) != r.ID {
					valid = false
					break
				}
			}
		}
		if !valid {
			fail("Skipped: a tag changed identity.")
			continue
		}
		out, err := d.run(ctx, append([]string{"image", "rm", "--no-prune"}, r.Refs...)...)
		if err != nil {
			fail(err.Error())
			continue
		}
		results = append(results, Result{label, strings.TrimSpace(string(out)), true})
	}
	return results
}

func rowsFor(s Snapshot) []Row {
	var rows []Row
	for _, i := range s.Images {
		refs := []Container{}
		for _, c := range s.Containers {
			if c.Image == i.ID {
				refs = append(refs, c)
			}
		}
		for _, tag := range i.Tags {
			pos := strings.LastIndex(tag, ":")
			repo, t := tag, "<none>"
			if pos > strings.LastIndex(tag, "/") {
				repo, t = tag[:pos], tag[pos+1:]
			}
			rows = append(rows, Row{i, repo, t, tag, i.ID + "|" + tag, refs})
		}
		if len(i.Tags) == 0 {
			repo := "<untagged>"
			if len(i.Digests) > 0 {
				repo = strings.Split(i.Digests[0], "@")[0]
			}
			rows = append(rows, Row{i, repo, "<none>", i.ID, i.ID + "|" + i.ID, refs})
		}
	}
	return rows
}
func shortID(s string) string {
	s = strings.TrimPrefix(s, "sha256:")
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
