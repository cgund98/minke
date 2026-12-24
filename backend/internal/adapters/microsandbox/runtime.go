// Package microsandbox runs each session in a small virtual machine of its own, with
// microsandbox (msb). A VM has its own kernel and its own Docker, so an agent may be root in
// it. Only what this computer refuses holds an agent there: what is mounted, and how.
//
// There is no daemon. Each VM that runs hangs on a child process of the API, its holder,
// whose input the API keeps open. However the API ends, that input ends too, and the VM with it.
package microsandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Runtime implements sandbox.Runtime.
type Runtime struct {
	owner   string
	home    string // Of msb: images, VMs, and volumes. All copies of Minke share it.
	program string // msb itself.
	helper  string // The folder with minke-guest, which VMs see.
	logger  *slog.Logger

	files        programFiles
	checkUsable  func() error                              // Another one in tests.
	extraEnv     []string                                  // Only in tests.
	guestProgram func(architecture string) ([]byte, error) // As above.

	sweeping      sync.Mutex // Held for the whole sweep.
	swept         bool
	helperOnce    sync.Mutex
	helperIsThere bool
	// imagesInUse is held for reading while a VM is made from an image, which nothing else
	// holds on to yet.
	imagesInUse sync.RWMutex

	mu       sync.Mutex // Guards what follows. Never held during a call.
	vms      map[string]*vm
	watchers map[*watcher]struct{}
	fetching map[string]chan struct{} // By image: who gets it holds the one place.
}

type watcher struct{ look func(id string) }

var _ sandbox.Runtime = (*Runtime)(nil)

// New returns a Runtime that keeps VMs and images in home, and minke-guest in helper. It
// does nothing yet: Probe says whether this computer can run VMs.
func New(owner, home, helper string, logger *slog.Logger) *Runtime {
	r := &Runtime{
		owner: owner, home: home, helper: helper, logger: logger,
		program:      filepath.Join(home, "runtime", version, "msb"),
		guestProgram: guest.Program,
		vms:          make(map[string]*vm), watchers: make(map[*watcher]struct{}), fetching: make(map[string]chan struct{}),
	}
	r.checkUsable = r.usable
	return r
}

// find returns a VM of ours. One that has its name and other labels is not there as far as
// the caller is concerned.
func (r *Runtime) find(ctx context.Context, ref sandbox.Ref) (inspectedVM, error) {
	found, err := r.inspect(ctx, nameOf(ref))
	if err != nil {
		return inspectedVM{}, err
	}
	if refOf(found.Config.Labels) != ref {
		return inspectedVM{}, fmt.Errorf("%w: the VM %s is not ours", sandbox.ErrNotFound, nameOf(ref))
	}
	return found, nil
}

// vm returns what this Minke knows of a VM. It is there also for one that does not exist.
func (r *Runtime) vm(ref sandbox.Ref) *vm {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := nameOf(ref)
	if r.vms[name] == nil {
		r.vms[name] = &vm{name: name, id: ref.ID}
	}
	return r.vms[name]
}

// Create implements sandbox.Runtime. msb can only make a VM that runs, so it is stopped
// again. If Minke ends in between, the next one stops it.
//
// The session's Docker disk can be in one VM at a time. So an older VM of the session is
// stopped, once the image is there: a missing image is the usual thing to go wrong.
func (r *Runtime) Create(ctx context.Context, ref sandbox.Ref, spec sandbox.Spec) error {
	if err := r.Remove(ctx, ref); err != nil {
		return err
	}
	helper, err := r.helperFolder()
	if err != nil {
		return err
	}
	if spec.Mounts, err = resolved(spec.Mounts); err != nil {
		return err
	}
	content, err := sandboxfile(ref, spec, helper, rand.Text())
	if err != nil {
		return err
	}
	if err := r.createFrom(ctx, ref, spec, content); err != nil {
		return err
	}
	if spec.ImageArchive != "" {
		r.removeOldImports(ctx, spec.Image)
	}
	return nil
}

func (r *Runtime) createFrom(ctx context.Context, ref sandbox.Ref, spec sandbox.Spec, content []byte) error {
	r.imagesInUse.RLock()
	defer r.imagesInUse.RUnlock()
	if err := r.ensureImage(ctx, spec.Image, spec.ImageArchive); err != nil {
		return err
	}
	if err := r.ensureDisks(ctx, ref, spec); err != nil {
		return err
	}
	if err := r.stopOthers(ctx, ref); err != nil {
		return err
	}
	// Not through a file, which would have the project's variables in it.
	createCtx, cancelCreate := context.WithTimeout(ctx, callTimeout)
	defer cancelCreate()
	_, err := r.callWithInput(createCtx, bytes.NewReader(content), "create", "--quiet", "--name", nameOf(ref), "--file", "/dev/stdin")
	if err != nil && ctx.Err() == nil && createCtx.Err() != nil {
		err = errNoAnswer
	}
	if err == nil {
		err = r.end(ctx, nameOf(ref), callTimeout)
	}
	if err != nil { // It can leave half a VM under the name.
		cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanUpTimeout)
		defer cancel()
		if removeErr := r.Remove(cleanCtx, ref); removeErr != nil {
			r.logger.Warn("could not remove what is left of a VM", "vm", nameOf(ref), "error", removeErr)
		}
	}
	return err
}

// resolved follows the links in what is mounted, once. msb takes no path with one, so what
// is put in its place later is not followed at a start.
func resolved(mounts []sandbox.Mount) ([]sandbox.Mount, error) {
	mounts = slices.Clone(mounts)
	for i, m := range mounts {
		if m.Volume {
			continue
		}
		source, err := filepath.EvalSymlinks(m.Source)
		if err != nil {
			return nil, err
		}
		mounts[i].Source = source
	}
	return mounts, nil
}

// hasImage is an error unless msb answers.
func (r *Runtime) hasImage(ctx context.Context, image string) (bool, error) {
	_, err := r.call(ctx, "image", "inspect", "--format", "json", image)
	var no *commandError
	if errors.As(err, &no) && strings.HasPrefix(no.message, "image not found") {
		return false, nil
	}
	return err == nil, err
}

// ensureImage gets a missing image. Others that need the same one wait, and then find it.
func (r *Runtime) ensureImage(ctx context.Context, image, archive string) error {
	if there, err := r.hasImage(ctx, image); there || err != nil {
		return err
	}
	r.mu.Lock()
	if r.fetching[image] == nil {
		r.fetching[image] = make(chan struct{}, 1)
	}
	place := r.fetching[image]
	r.mu.Unlock()
	select {
	case place <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-place }()
	if there, err := r.hasImage(ctx, image); there || err != nil {
		return err
	}
	if archive != "" {
		return r.importImage(ctx, image, archive)
	}
	r.logger.Info("pulling an image for VMs", "image", image)
	_, err := r.callFor(ctx, "pull", "--quiet", image)
	if err == nil || ctx.Err() != nil || errors.Is(err, sandbox.ErrUnavailable) {
		return err
	}
	return fmt.Errorf("there is no image %s for VMs on this computer, and it could not be downloaded. "+
		"VMs do not see the images that Docker has. microsandbox says: %v", image, err) //nolint:errorlint // For people.
}

// ensureDisks makes the session's volumes that are disks. msb makes the others itself.
func (r *Runtime) ensureDisks(ctx context.Context, ref sandbox.Ref, spec sandbox.Spec) error {
	var there []string
	for _, m := range spec.Mounts {
		if !m.Volume || m.DiskGB == 0 {
			continue
		}
		if there == nil {
			var err error
			if there, err = r.volumes(ctx); err != nil {
				return err
			}
		}
		name := volumeName(ref, m.Source)
		if slices.Contains(there, name) {
			continue
		}
		if _, err := r.call(ctx, "volume", "create", "--quiet", "--kind", "disk", "--size", strconv.Itoa(m.DiskGB)+"G", name); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) stopOthers(ctx context.Context, ref sandbox.Ref) error {
	all, err := r.List(ctx, ref.Owner)
	if err != nil {
		return err
	}
	for _, other := range all {
		if other.Ref.ID == ref.ID && other.Ref != ref && other.State != sandbox.StateStopped {
			if err := r.Stop(ctx, other.Ref, stopOthersGrace); err != nil {
				return err
			}
		}
	}
	return nil
}

// Remove implements sandbox.Runtime. The session's volumes stay, for its next VM.
func (r *Runtime) Remove(ctx context.Context, ref sandbox.Ref) error {
	if _, err := r.find(ctx, ref); err != nil {
		if errors.Is(err, sandbox.ErrNotFound) {
			return nil
		}
		return err
	}
	if err := r.Stop(ctx, ref, 0); err != nil && !errors.Is(err, sandbox.ErrNotFound) {
		return err
	}
	_, err := r.call(ctx, "remove", "--quiet", "--force", nameOf(ref))
	if err != nil && !errors.Is(err, sandbox.ErrNotFound) {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.vms, nameOf(ref))
	return nil
}

// RemoveVolumes implements sandbox.Runtime.
func (r *Runtime) RemoveVolumes(ctx context.Context, owner, id string) error {
	all, err := r.volumes(ctx)
	if err != nil {
		return err
	}
	for _, name := range all {
		if strings.HasPrefix(name, volumePrefix(owner, id)) {
			if _, removeErr := r.call(ctx, "volume", "remove", "--quiet", name); removeErr != nil {
				err = errors.Join(err, removeErr)
			}
		}
	}
	return err
}

// Inspect implements sandbox.Runtime.
func (r *Runtime) Inspect(ctx context.Context, ref sandbox.Ref) (sandbox.Facts, error) {
	found, err := r.find(ctx, ref)
	if err != nil {
		return sandbox.Facts{}, err
	}
	return r.facts(found), nil
}

func (r *Runtime) facts(found inspectedVM) sandbox.Facts {
	ref := refOf(found.Config.Labels)
	facts := sandbox.Facts{Ref: ref, State: sandbox.StateStopped, Layer: found.Config.Labels[layerLabel], Name: found.Name}
	switch run := r.vm(ref).current(); {
	case run != nil && run.stopping.Err() == nil && found.Status == statusRunning:
		facts.State, facts.Boot, facts.StartedAt = sandbox.StateRunning, run.boot, run.startedAt
	case isUp(found.Status): // A stop was cut off, or somebody else has started it.
		facts.State = sandbox.StateMustStop
	case run == nil && (found.Status == statusCreated || found.Status == statusStarting):
		facts.State = sandbox.StatePartial
	default:
		facts.EndedAt = parsedTime(found.UpdatedAt)
	}
	return facts
}

// List implements sandbox.Runtime.
func (r *Runtime) List(ctx context.Context, owner string) ([]sandbox.Facts, error) {
	listed, err := r.list(ctx, owner)
	if err != nil {
		return nil, err
	}
	var all []sandbox.Facts
	for _, one := range listed {
		found, err := r.inspect(ctx, one.Name) // The list has no labels.
		if errors.Is(err, sandbox.ErrNotFound) {
			continue // Removed just now.
		}
		if err != nil {
			return nil, err
		}
		if ref := refOf(found.Config.Labels); ref.Owner == owner && nameOf(ref) == found.Name {
			all = append(all, r.facts(found))
		}
	}
	return all, nil
}

// Watch implements sandbox.Runtime. It tells of VMs that ended.
func (r *Runtime) Watch(ctx context.Context, look func(id string)) error {
	w := &watcher{look}
	r.mu.Lock()
	r.watchers[w] = struct{}{}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.watchers, w)
	}()
	<-ctx.Done()
	return ctx.Err()
}

func (r *Runtime) tellWatchers(id string) {
	r.mu.Lock()
	var looks []func(string)
	for w := range r.watchers {
		looks = append(looks, w.look)
	}
	r.mu.Unlock()
	for _, look := range looks {
		look(id)
	}
}
