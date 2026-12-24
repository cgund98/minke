package imagearchive

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

type entry struct{ name, content string }

func pack(t *testing.T, at time.Time, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for _, e := range entries {
		require.NoError(t, w.WriteHeader(&tar.Header{Name: e.name, Size: int64(len(e.content)), Mode: 0o644, ModTime: at}))
		_, err := io.WriteString(w, e.content)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return out.Bytes()
}

func write(t *testing.T, content []byte) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "agent.tar")
	require.NoError(t, os.WriteFile(name, content, 0o600))
	return name
}

func asJSON(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	require.NoError(t, err)
	return string(text)
}

func blobOf(content string) entry { return entry{blobName(digestOf([]byte(content))), content} }

func described(content string) descriptor {
	return descriptor{MediaType: "application/vnd.oci.image.manifest.v1+json", Digest: digestOf([]byte(content)), Size: int64(len(content))}
}

// image is one as Docker writes it: a configuration, a layer, and a manifest.
type image struct{ config, layer, manifest string }

func newImage(t *testing.T, architecture, layer string) image {
	t.Helper()
	i := image{config: asJSON(t, map[string]any{"architecture": architecture, "os": "linux", "layer": layer}), layer: layer}
	i.manifest = asJSON(t, map[string]any{"config": described(i.config), "layers": []descriptor{described(layer)}})
	return i
}

func (i image) id() string { return digestOf([]byte(i.config)) }

func (i image) blobs() []entry {
	return []entry{blobOf(i.config), blobOf(i.layer), blobOf(i.manifest)}
}

func indexOf(t *testing.T, manifests ...descriptor) string {
	t.Helper()
	return asJSON(t, map[string]any{"schemaVersion": 2, "manifests": manifests})
}

func (i image) older(t *testing.T, tags ...string) string {
	t.Helper()
	return asJSON(t, []olderManifest{{Config: blobName(i.id()), RepoTags: tags, Layers: []string{blobOf(i.layer).name}}})
}

func named(d descriptor, name string) descriptor {
	d.Annotations = map[string]string{"io.containerd.image.name": name, "org.opencontainers.image.ref.name": "1"}
	return d
}

// The three ways in which Docker writes one, and what it adds.
func layouts(t *testing.T, i image) map[string][]entry {
	t.Helper()
	direct := named(described(i.manifest), "acme/agent:1")
	proof := `{"config":{},"layers":[]}`
	attestation := described(proof)
	attestation.Annotations = map[string]string{"vnd.docker.reference.type": "attestation-manifest"}
	elsewhere := described("the image for another processor, which was not saved")
	inside := indexOf(t, described(i.manifest), attestation, elsewhere)
	return map[string][]entry{
		"buildx, for docker": append(i.blobs(), entry{"index.json", indexOf(t, direct)}, entry{"manifest.json", i.older(t, "acme/agent:1")}),
		"buildx, oci":        append(i.blobs(), entry{"./index.json", indexOf(t, direct)}),
		"docker save": append(i.blobs(), blobOf(proof), blobOf(inside),
			entry{"index.json", indexOf(t, named(described(inside), "acme/agent:1"), named(described(inside), "acme/agent:2"))},
			entry{"manifest.json", i.older(t, "acme/agent:1", "acme/agent:2")}),
		"before Docker 25": {
			{"c.json", i.config}, {"l/layer.tar", i.layer}, {"repositories", `{"acme/agent":{"1":"l"}}`},
			{"manifest.json", asJSON(t, []olderManifest{{Config: "c.json", RepoTags: []string{"acme/agent:1"}, Layers: []string{"l/layer.tar"}}})},
		},
	}
}

func TestOneImageHasOneID(t *testing.T) {
	i := newImage(t, "arm64", "files")
	for name, entries := range layouts(t, i) {
		for _, at := range []time.Time{time.Unix(1, 0), time.Unix(2, 0)} {
			a, err := Open(write(t, pack(t, at, entries...)))
			require.NoError(t, err, name)
			assert.Equal(t, i.id(), a.ID, name)
			assert.Equal(t, "arm64", a.Architecture, name)
			require.NoError(t, a.Close())
		}
	}
}

func TestNamesAreLeftOut(t *testing.T) {
	i := newImage(t, "arm64", "files")
	for name, entries := range layouts(t, i) {
		a, err := Open(write(t, pack(t, time.Unix(1, 0), entries...)))
		require.NoError(t, err, name)
		var out bytes.Buffer
		require.NoError(t, a.WriteWithoutNames(&out), name)
		require.NoError(t, a.Close())
		assert.NotContains(t, out.String(), "acme/agent", name)
		again, err := Open(write(t, out.Bytes()))
		require.NoError(t, err, name)
		assert.Equal(t, i.id(), again.ID, name)
		require.NoError(t, again.Close())
		assert.Contains(t, out.String(), i.layer, name)
	}
}

func TestFilesThatCannotBeUsed(t *testing.T) {
	i, other := newImage(t, "arm64", "files"), newImage(t, "arm64", "others")
	whole := pack(t, time.Unix(1, 0), layouts(t, i)["docker save"]...)
	at := time.Unix(1, 0)
	windows := `{"architecture":"arm64","os":"windows"}`
	forged := i.blobs()
	forged[0].content = strings.Replace(forged[0].content, "arm64", "amd64", 1)
	for name, one := range map[string]struct {
		content []byte
		want    string
	}{
		"empty":          {nil, "not complete"},
		"cut off":        {whole[:len(whole)/2], "not complete"},
		"no index yet":   {pack(t, at, i.blobs()...), "not complete"},
		"layer missing":  {pack(t, at, blobOf(i.config), blobOf(i.manifest), entry{"index.json", indexOf(t, described(i.manifest))}), "not complete"},
		"changed":        {pack(t, at, append(forged, entry{"index.json", indexOf(t, described(i.manifest))})...), "not complete"},
		"text":           {[]byte(strings.Repeat("FROM debian\n", 100)), "not an image"},
		"other tar":      {pack(t, at, entry{"main.go", "package main"}), "not an image"},
		"compressed":     {[]byte("\x1f\x8b\x08\x00 and so on"), "compressed"},
		"not for Linux":  {pack(t, at, entry{"c", windows}, entry{"manifest.json", `[{"Config":"c"}]`}), "for windows"},
		"two images":     {pack(t, at, append(append(i.blobs(), other.blobs()...), entry{"index.json", indexOf(t, described(i.manifest), described(other.manifest))})...), "has 2 images"},
		"two, older":     {pack(t, at, entry{"manifest.json", `[{"Config":"a"},{"Config":"b"}]`}), "has 2 images"},
		"two that argue": {pack(t, at, append(append(i.blobs(), other.blobs()...), entry{"index.json", indexOf(t, described(i.manifest))}, entry{"manifest.json", other.older(t)})...), "not an image"},
	} {
		_, err := Open(write(t, one.content))
		require.ErrorContains(t, err, one.want, name)
	}
	_, err := Open(t.TempDir())
	require.ErrorContains(t, err, "not an image")
}

func TestFinder(t *testing.T) {
	project := t.TempDir()
	i := newImage(t, "arm64", "files")
	put := func(name string) {
		path := filepath.Join(project, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, pack(t, time.Unix(1, 0), layouts(t, i)["docker save"]...), 0o600))
	}
	put(".minke/images/agent.tar")
	put(".minke/worktrees/one/agent.tar")
	put("committed.tar")
	require.NoError(t, os.Symlink("images/agent.tar", filepath.Join(project, ".minke/link.tar")))
	require.NoError(t, os.Symlink("worktrees/one/agent.tar", filepath.Join(project, ".minke/bad.tar")))
	tracked := func(_ context.Context, _, path string) (bool, error) {
		return filepath.Base(path) == "committed.tar", nil
	}
	finder := NewFinder("arm64", tracked)

	full := filepath.Join(project, ".minke/images/agent.tar")
	for _, name := range []string{".minke/images/agent.tar", ".minke/link.tar", full} {
		found, err := finder.Look(t.Context(), project, name)
		require.NoError(t, err, name)
		assert.Equal(t, i.id(), found.ID)
		assert.Equal(t, "agent.tar", filepath.Base(found.Path))
	}
	// Most Macs take these for the same folder.
	if _, err := os.Stat(filepath.Join(project, ".MINKE/Worktrees")); err == nil {
		_, err := finder.Look(t.Context(), project, ".MINKE/Worktrees/one/agent.tar")
		require.ErrorContains(t, err, "an agent can change it")
	}
	for name, want := range map[string]string{
		"none.tar":                       "Build it with: docker buildx build --platform linux/arm64 --output type=docker,dest=none.tar sandbox",
		".minke/worktrees/one/agent.tar": "an agent can change it",
		".minke/bad.tar":                 "an agent can change it",
		"committed.tar":                  "in the project's Git",
		".minke":                         "not an image",
	} {
		_, err := finder.Look(t.Context(), project, name)
		require.ErrorIs(t, err, sandboxconfig.ErrInvalid, name)
		require.ErrorContains(t, err, want, name)
	}
	_, err := NewFinder("amd64", tracked).Look(t.Context(), project, ".minke/images/agent.tar")
	require.ErrorContains(t, err, "is for arm64, and this computer needs amd64")
	assert.Contains(t, finder.BuildCommand("my images/it's.tar"), `--output 'type=docker,dest=my images/it'\''s.tar' sandbox`)
}
