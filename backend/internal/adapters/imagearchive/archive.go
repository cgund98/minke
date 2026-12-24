// Package imagearchive reads the .tar files into which Docker's tools save an image. It
// knows neither Docker nor what runs the image.
package imagearchive

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"syscall"
)

const (
	// maxDocument is far more than any manifest or configuration needs.
	maxDocument = 4 << 20
	// maxNesting is how deep indexes are followed. docker save writes one inside of another.
	maxNesting = 3

	indexName    = "index.json"    // Of the layout of today.
	manifestName = "manifest.json" // Of Docker's older one. Most files have both.
	tagsName     = "repositories"  // Of one that is older still. It only has names.
)

// Why a file cannot be used.
var (
	errNotComplete = errors.New("is not complete. If a build is still running, wait for it, and send the message again")
	errNotAnImage  = errors.New("is not an image. Make it with docker save, or with docker buildx build --output type=docker")
	errCompressed  = errors.New("is compressed. Minke needs it as a plain .tar file")
)

// descriptor points to a part of an image by the digest of its content.
type descriptor struct {
	MediaType   string            `json:"mediaType,omitempty"`
	Digest      string            `json:"digest"`
	Size        int64             `json:"size"`
	Platform    *platform         `json:"platform,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

type platform struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
	Variant      string `json:"variant,omitempty"`
}

// olderManifest is an entry of manifest.json.
type olderManifest struct {
	Config   string   `json:"Config"`
	RepoTags []string `json:"RepoTags"`
	Layers   []string `json:"Layers"`
}

// Archive is an open file with exactly one image in it.
type Archive struct {
	// ID is the digest of the image's configuration, "sha256:…". Two builds of the same image
	// have the same one, though the files differ.
	ID           string
	Architecture string

	file  *os.File
	info  os.FileInfo
	sizes map[string]int64 // Of what is in the file.
	// What the new index.json and manifest.json say. Nil for a file without one.
	index *descriptor
	older *olderManifest
}

// Open reads what is in the file, but not the large parts. The path has to be free of links.
// The errors complete a sentence that begins with the file's name.
func Open(name string) (_ *Archive, err error) {
	// Without O_NONBLOCK, opening a named pipe would wait for a writer.
	file, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) //nolint:gosec // The user names it.
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = file.Close()
		}
	}()
	a := &Archive{file: file}
	if a.info, err = file.Stat(); err != nil {
		return nil, err
	}
	if !a.info.Mode().IsRegular() {
		return nil, errNotAnImage
	}
	if err := a.look(); err != nil {
		return nil, err
	}
	return a, nil
}

// Close closes the file.
func (a *Archive) Close() error { return a.file.Close() }

func (a *Archive) look() error {
	var start [4]byte
	n, _ := a.file.ReadAt(start[:], 0)
	for _, magic := range []string{"\x1f\x8b", "\x28\xb5\x2f\xfd", "BZh", "\xfd7zX"} {
		if strings.HasPrefix(string(start[:n]), magic) {
			return errCompressed
		}
	}
	a.sizes = map[string]int64{}
	err := a.each(func(name string, header *tar.Header, _ io.Reader) error {
		if _, twice := a.sizes[name]; !twice {
			a.sizes[name] = header.Size
		}
		return nil
	})
	switch {
	case errors.Is(err, tar.ErrHeader) && len(a.sizes) == 0:
		return errNotAnImage
	case errors.Is(err, tar.ErrHeader), errors.Is(err, io.ErrUnexpectedEOF), err == nil && len(a.sizes) == 0:
		return errNotComplete
	case err != nil:
		return err
	}
	_, hasIndex := a.sizes[indexName]
	_, hasOlder := a.sizes[manifestName]
	switch {
	case hasIndex:
		if err := a.lookAtIndex(); err != nil || !hasOlder {
			return err
		}
		return a.lookAtOlder(true)
	case hasOlder:
		return a.lookAtOlder(false)
	case a.hasFolder("blobs"): // Both come last in the file.
		return errNotComplete
	}
	return errNotAnImage
}

func (a *Archive) hasFolder(folder string) bool {
	for name := range a.sizes {
		if strings.HasPrefix(name, folder+"/") {
			return true
		}
	}
	return false
}

// each calls visit for everything in the file. What visit does not read is skipped fast.
func (a *Archive) each(visit func(name string, header *tar.Header, content io.Reader) error) error {
	// A reader of its own, so that nothing depends on where the last one ended.
	in := tar.NewReader(io.NewSectionReader(a.file, 0, a.info.Size()))
	for {
		header, err := in.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := visit(path.Clean(header.Name), header, in); err != nil {
			return err
		}
	}
}

var errFound = errors.New("found")

// document returns a small file from the archive.
func (a *Archive) document(wanted string) ([]byte, error) {
	if size, ok := a.sizes[wanted]; !ok {
		return nil, errNotComplete
	} else if size > maxDocument {
		return nil, errNotAnImage
	}
	var content []byte
	err := a.each(func(name string, _ *tar.Header, in io.Reader) (err error) {
		if name != wanted {
			return nil
		}
		if content, err = io.ReadAll(io.LimitReader(in, maxDocument)); err != nil {
			return err
		}
		return errFound
	})
	if errors.Is(err, errFound) {
		return content, nil
	}
	return nil, errors.Join(errNotComplete, err)
}

func (a *Archive) decode(name string, into any) error {
	content, err := a.document(name)
	if err != nil {
		return err
	}
	if json.Unmarshal(content, into) != nil {
		return errNotAnImage
	}
	return nil
}

var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func digestOf(content []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(content)) }

// blob returns the part with this digest, and checks that it is.
func (a *Archive) blob(digest string) ([]byte, error) {
	content, err := a.document(blobName(digest))
	if err == nil && digestOf(content) != digest {
		err = errNotComplete
	}
	return content, err
}

func blobName(digest string) string { return "blobs/" + strings.Replace(digest, ":", "/", 1) }

// lookAtIndex finds the image in the layout of today.
func (a *Archive) lookAtIndex() error {
	var index struct {
		Manifests []descriptor `json:"manifests"`
	}
	if err := a.decode(indexName, &index); err != nil {
		return err
	}
	images := map[string]foundImage{}
	isMissing, err := a.collect(index.Manifests, 0, images)
	switch {
	case err != nil:
		return err
	case len(images) > 1:
		return fmt.Errorf("has %d images. Save only one", len(images))
	case len(images) == 0 && isMissing:
		return errNotComplete
	case len(images) == 0:
		return errNotAnImage
	}
	for id, image := range images {
		for _, layer := range image.layers {
			if size, ok := a.sizes[blobName(layer.Digest)]; !ok || size != layer.Size {
				return errNotComplete
			}
		}
		content, err := a.blob(id)
		if err != nil {
			return err
		}
		a.index = &descriptor{MediaType: image.manifest.MediaType, Digest: image.manifest.Digest, Size: image.manifest.Size, Platform: image.manifest.Platform}
		return a.configured(content)
	}
	return nil
}

type foundImage struct {
	manifest descriptor
	layers   []descriptor
}

// collect follows the descriptors to images, by their IDs. An index can name processors
// that were not saved, so what is missing is only noted.
func (a *Archive) collect(from []descriptor, depth int, into map[string]foundImage) (isMissing bool, err error) {
	for _, d := range from {
		if d.Annotations["vnd.docker.reference.type"] != "" || d.Platform != nil && d.Platform.OS == "unknown" {
			continue // Says how an image was built.
		}
		if !digestPattern.MatchString(d.Digest) || depth >= maxNesting {
			return false, errNotAnImage
		}
		if _, ok := a.sizes[blobName(d.Digest)]; !ok {
			isMissing = true
			continue
		}
		content, err := a.blob(d.Digest)
		if err != nil {
			return false, err
		}
		var document struct {
			Manifests []descriptor `json:"manifests"`
			Config    descriptor   `json:"config"`
			Layers    []descriptor `json:"layers"`
		}
		if json.Unmarshal(content, &document) != nil {
			return false, errNotAnImage
		}
		if document.Manifests != nil {
			inside, err := a.collect(document.Manifests, depth+1, into)
			if err != nil {
				return false, err
			}
			isMissing = isMissing || inside
			continue
		}
		if !digestPattern.MatchString(document.Config.Digest) {
			return false, errNotAnImage
		}
		into[document.Config.Digest] = foundImage{manifest: d, layers: document.Layers}
	}
	return isMissing, nil
}

// lookAtOlder finds the image in manifest.json. Next to an index, it only has to name the
// same one.
func (a *Archive) lookAtOlder(isKnown bool) error {
	var all []olderManifest
	if err := a.decode(manifestName, &all); err != nil {
		return err
	}
	if len(all) == 0 {
		return errNotAnImage
	}
	if len(all) > 1 {
		return fmt.Errorf("has %d images. Save only one", len(all))
	}
	content, err := a.document(path.Clean(all[0].Config))
	if err != nil {
		return err
	}
	for _, layer := range all[0].Layers {
		if _, ok := a.sizes[path.Clean(layer)]; !ok {
			return errNotComplete
		}
	}
	a.older = &olderManifest{Config: all[0].Config, Layers: all[0].Layers}
	if isKnown {
		if digestOf(content) != a.ID {
			return errNotAnImage
		}
		return nil
	}
	return a.configured(content)
}

func (a *Archive) configured(content []byte) error {
	var config platform
	if json.Unmarshal(content, &config) != nil || config.Architecture == "" {
		return errNotAnImage
	}
	if config.OS != "linux" {
		return fmt.Errorf("is an image for %s, and not for Linux", config.OS)
	}
	a.ID, a.Architecture = digestOf(content), config.Architecture
	return nil
}

// WriteWithoutNames writes the archive with the names of its image left out. Whoever loads
// it would otherwise also take those on, and one can be the name of another image.
func (a *Archive) WriteWithoutNames(out io.Writer) error {
	written := tar.NewWriter(out)
	replaced := map[string]any{tagsName: nil, indexName: nil, manifestName: nil}
	if a.index != nil {
		replaced[indexName] = map[string]any{"schemaVersion": 2, "manifests": []descriptor{*a.index}}
	}
	if a.older != nil {
		replaced[manifestName] = []olderManifest{*a.older}
	}
	err := a.each(func(name string, header *tar.Header, content io.Reader) error {
		if document, ok := replaced[name]; ok {
			if document == nil {
				return nil
			}
			replaced[name] = nil // Only once.
			text, err := json.Marshal(document)
			if err != nil {
				return err
			}
			header = &tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Size: int64(len(text)), ModTime: header.ModTime}
			content = bytes.NewReader(text)
		}
		if err := written.WriteHeader(header); err != nil {
			return err
		}
		_, err := io.Copy(written, content) //nolint:gosec // As much as is in the file.
		return err
	})
	return errors.Join(err, written.Close())
}
