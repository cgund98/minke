package microsandbox

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	// The labels say whose a VM is. A name alone proves nothing.
	ownerLabel      = "dev.minke.owner"
	idLabel         = "dev.minke.id"
	generationLabel = "dev.minke.generation"
	// layerLabel is made anew with each VM, and names its files.
	layerLabel = "dev.minke.layer"
	userLabel  = "dev.minke.user"

	// diskGB is the VM's own disk, for setup commands that install a toolchain. msb would
	// give it 4. The file takes only what is used.
	diskGB = 20
)

// ownerPart is of the owner's ID, in the names. All copies of Minke share one msb.
func ownerPart(owner string) string { return strings.ToLower(owner[:min(8, len(owner))]) }

func nameOf(ref sandbox.Ref) string {
	return fmt.Sprintf("minke-%s-%s-g%d", ownerPart(ref.Owner), ref.ID, ref.Generation)
}

// volumePrefix is of the names of all volumes of a session. No session's ID has a dot, so
// none starts like another's.
func volumePrefix(owner, id string) string { return "minke-" + ownerPart(owner) + "." + id + "." }

// volumeName makes a volume the session's own, also where the Spec names one for a whole
// project: between two VMs, locks on files do not work, and shared caches break.
func volumeName(ref sandbox.Ref, source string) string {
	return volumePrefix(ref.Owner, ref.ID) + fmt.Sprintf("%x", sha256.Sum256([]byte(source)))[:12]
}

// sandboxfile is what msb makes a VM of. It is JSON, which is YAML too, so that no name can
// break out of its quotes.
func sandboxfile(ref sandbox.Ref, spec sandbox.Spec, helperFolder, layer string) ([]byte, error) {
	env := map[string]string{}
	for _, variable := range spec.Env {
		name, value, _ := strings.Cut(variable, "=")
		env[name] = value
	}
	mounts := []map[string]any{{"bind": helperFolder, "target": path.Dir(guest.Command), "readonly": true}}
	for _, m := range spec.Mounts {
		if strings.ContainsAny(m.Target, ":;,") {
			return nil, fmt.Errorf(`a VM cannot use a folder with ":", ";", or "," in its path, such as %s. Rename it, or use a container`, m.Target)
		}
		mount := map[string]any{"target": m.Target}
		switch {
		case m.Volume && m.DiskGB > 0:
			mount["named"], mount["create"] = volumeName(ref, m.Source), "existing"
		case m.Volume:
			mount["named"], mount["create"] = volumeName(ref, m.Source), "ensure-exists"
		default:
			mount["bind"] = m.Source
			// On this computer, everything belongs to the person, with its real mode and links. The
			// owners that a container of the agent sets are noted beside that.
			mount["stat_virtualization"], mount["host_permissions"] = "relaxed", "mirror"
			mount["uid"], mount["gid"] = spec.User.UID, spec.User.GID
		}
		if m.ReadOnly {
			mount["readonly"] = true
		}
		mounts = append(mounts, mount)
	}
	return json.Marshal(map[string]any{
		// Never the short form, for which a path is a folder of this computer to start from.
		"image":  map[string]any{"oci": spec.Image, "upper_size": strconv.Itoa(diskGB) + "G"},
		"cpus":   spec.CPUs,
		"memory": strconv.Itoa(spec.MemoryMB) + "M",
		"user":   "0:0", // For what keeps the VM up. Programs name their own.
		// The internet, and nothing of this computer or the networks that it is in.
		"network": "public",
		// Or the image's would come before our own command.
		"entrypoint": []string{}, "cmd": []string{},
		"pull_policy": "never", // Create has done it.
		"workdir":     spec.Dir,
		"env":         env,
		"labels": map[string]string{
			ownerLabel: ref.Owner, idLabel: ref.ID, generationLabel: strconv.Itoa(ref.Generation),
			layerLabel: layer, userLabel: fmt.Sprintf("%d:%d", spec.User.UID, spec.User.GID),
		},
		"mounts": mounts,
	})
}

func refOf(labels map[string]string) sandbox.Ref {
	generation, _ := strconv.Atoi(labels[generationLabel])
	return sandbox.Ref{Owner: labels[ownerLabel], ID: labels[idLabel], Generation: generation}
}
