package sandbox

import (
	"context"
	"errors"
	"slices"
	"time"
)

const (
	sampleTimeout = 5 * time.Second
	// maxPorts keeps a program that listens everywhere from taking this computer's ports.
	maxPorts = 20
)

// Details is what a person can know about a sandbox beyond its Status.
type Details struct {
	RuntimeName string // For people, such as "Docker".
	Name, ID    string // In the runtime. Empty when there is none.
	Runtime     RuntimeName
	Spec        Spec // What it was made of. Empty before the first start.
	Setup       []string
	SetupDone   int   // How many of Setup have succeeded in this sandbox.
	MemoryUsed  int64 // In bytes. 0 when unknown.
	Ports       []Port
	// DockerProblem says why a VM has no Docker of its own.
	DockerProblem string
}

// Details measures a sandbox that runs. It also opens the ports on this computer that
// lead to the servers in it, and closes those whose server has gone.
func (s *Service) Details(ctx context.Context, sessionID string) (Details, error) {
	supervisor := s.find(sessionID)
	if supervisor == nil {
		return Details{}, ErrNoRecord
	}
	row := *supervisor.shown.Load()
	backend := s.backends[row.Runtime]
	details := Details{RuntimeName: backend.Health().Info.Name, Runtime: row.Runtime, Spec: row.Spec, Setup: row.Setup}
	if row.Seen != nil {
		details.Name, details.ID = row.Seen.Name, row.Seen.Layer
		if row.SetupLayer == row.Seen.Layer {
			details.SetupDone = min(row.SetupDone, len(row.Setup))
		}
	}
	if !row.running() || !backend.Health().Up {
		return details, nil
	}
	ref := Ref{Owner: s.owner, ID: row.ID, Generation: row.Generation}
	sampleCtx, cancel := context.WithTimeout(ctx, sampleTimeout)
	defer cancel()
	sample, err := backend.runtime.Sample(sampleCtx, ref)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, ErrNotRunning) && !errors.Is(err, ErrNotFound) {
			s.logger.Warn("could not measure a sandbox", "session", sessionID, "error", err)
		}
		return details, nil // It may just have stopped. The rest is still true.
	}
	details.MemoryUsed, details.DockerProblem = sample.MemoryUsed, sample.DockerProblem
	details.Ports, err = backend.processes.forward(ref, sample.Listening)
	if err != nil {
		s.logger.Warn("could not open a port for a sandbox", "session", sessionID, "error", err)
	}
	return details, nil
}

// HostPorts opens ports on this computer.
type HostPorts interface {
	// Open listens for this computer only, on the preferred port if it is free and not 0,
	// or else on any. Each connection is passed on to a new one from dial.
	Open(preferred int, dial func(ctx context.Context) (Connection, error)) (HostPort, error)
}

// HostPort is an open port.
type HostPort interface {
	Number() int
	Close() error // Also ends the connections.
}

// Port is a server in a sandbox, and where this computer reaches it.
type Port struct{ Inside, Outside int }

// forward opens a port on this computer for each port in the sandbox, and closes the
// others. They all close with the sandbox.
//
// The number outside is any free one, never on purpose the one inside. Otherwise a program
// in the sandbox could take the place of a server that this computer's programs expect
// there, such as a database, and get the password.
func (p *Processes) forward(ref Ref, inside []int) (ports []Port, err error) {
	if p.hostPorts == nil {
		return nil, nil
	}
	inside = slices.Compact(slices.Sorted(slices.Values(inside)))
	inside = inside[:min(len(inside), maxPorts)]
	p.forwarding.Lock() // One at a time, or two callers would open the same port twice.
	defer p.forwarding.Unlock()

	p.mu.Lock()
	known := p.open[ref]
	var closing []HostPort
	have := map[int]HostPort{}
	if known != nil {
		for number, port := range known.ports {
			if slices.Contains(inside, number) {
				have[number] = port
			} else {
				closing = append(closing, port)
				delete(known.ports, number)
			}
		}
	}
	p.mu.Unlock()
	closePorts(closing)
	if known == nil {
		return nil, nil
	}

	for _, number := range inside {
		if have[number] == nil {
			opened, openErr := p.hostPorts.Open(p.usedBefore[usedPort{ref.ID, number}], func(ctx context.Context) (Connection, error) {
				return p.dial(ctx, ref, number)
			})
			if openErr != nil {
				err = errors.Join(err, openErr)
				continue
			}
			p.mu.Lock()
			isOpen := p.open[ref] == known
			if isOpen {
				known.ports[number] = opened
			}
			p.mu.Unlock()
			if !isOpen { // Stopped in the meantime.
				closePorts([]HostPort{opened})
				return nil, err
			}
			have[number] = opened
			p.usedBefore[usedPort{ref.ID, number}] = opened.Number()
		}
		ports = append(ports, Port{Inside: number, Outside: have[number].Number()})
	}
	return ports, err
}

// usedPort is a port in a sandbox, of any generation.
type usedPort struct {
	id     string
	number int
}

func closePorts(ports []HostPort) {
	for _, port := range ports {
		_ = port.Close() // It listens no more, whatever this says.
	}
}
