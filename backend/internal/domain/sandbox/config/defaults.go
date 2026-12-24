package config

import "errors"

// DefaultsFile is the user's own file with defaults, which every project shares.
type DefaultsFile interface {
	Path() string
	// Read and Write are as those of Files.
	Read() (File, error)
	Write(expectedRevision string, settings Settings) (File, error)
}

// DefaultsState is what there is to know about the user's defaults.
type DefaultsState struct {
	File
	Path      string   // Also when there is no file.
	Invalid   error    // An *InvalidError, or nil.
	BuiltIn   Defaults // For what the file does not say.
	Effective Defaults // What counts. BuiltIn when Invalid is set.
}

// lookAtDefaults reads the user's file. It needs no approval: it is not from a
// repository, and only the user can write it.
func (f *Factory) lookAtDefaults() (DefaultsState, error) {
	file, err := f.defaultsFile.Read()
	state := DefaultsState{File: file, Path: f.defaultsFile.Path(), BuiltIn: f.builtIn, Effective: f.builtIn}
	if err != nil && !errors.Is(err, ErrInvalid) {
		return DefaultsState{}, err
	}
	if err == nil {
		state.Effective, err = f.checkDefaults(file.Settings)
	}
	state.Invalid = f.inDefaultsFile(err)
	return state, nil
}

// checkDefaults fills in what the user does not say. With an error, it returns the
// built-in defaults.
func (f *Factory) checkDefaults(settings Settings) (Defaults, error) {
	for name, isSet := range map[string]bool{
		"setup": settings.Setup != nil, "copy": settings.Copy != nil, "caches": settings.Caches != nil, "env": settings.Env != nil,
		"image_archive": settings.ImageArchive != nil,
	} {
		if isSet {
			return f.builtIn, invalid("%s belongs to one project. Move it to the %s of that project.", name, FilePath)
		}
	}
	config := settings.withDefaults(f.builtIn)
	if err := config.check(f.maxCPUs); err != nil {
		return f.builtIn, err
	}
	return Defaults{Image: config.Image, VMImage: config.VMImage, Runtime: config.Runtime, MemoryMB: config.MemoryMB, CPUs: config.CPUs}, nil
}

// inDefaultsFile makes an *InvalidError name the user's file and not the project's.
func (f *Factory) inDefaultsFile(err error) error {
	var wrong *InvalidError
	if errors.As(err, &wrong) {
		return &InvalidError{Message: wrong.Message, File: f.defaultsFile.Path()}
	}
	return err
}

// Defaults reads the user's defaults.
func (s *Service) Defaults() (DefaultsState, error) { return s.factory.lookAtDefaults() }

// ChangeDefaults writes the user's defaults into their file, which it creates if need
// be. What is nil in settings is taken out of the file.
func (s *Service) ChangeDefaults(expectedRevision string, settings Settings) (DefaultsState, error) {
	s.changingDefaults.Lock()
	defer s.changingDefaults.Unlock()
	if _, err := s.factory.checkDefaults(settings); err != nil {
		return DefaultsState{}, s.factory.inDefaultsFile(err)
	}
	if _, err := s.factory.defaultsFile.Write(expectedRevision, settings); err != nil {
		return DefaultsState{}, s.factory.inDefaultsFile(err)
	}
	return s.factory.lookAtDefaults()
}
