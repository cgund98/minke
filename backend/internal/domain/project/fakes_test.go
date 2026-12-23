package project

import "context"

// fakeRepository keeps what was stored last.
type fakeRepository struct{ stored []Project }

func (f *fakeRepository) List(context.Context) ([]Project, error) { return f.stored, nil }

func (f *fakeRepository) GetByID(context.Context, string) (Project, error) {
	return Project{}, ErrNotFound
}

func (f *fakeRepository) CreateOrTouch(_ context.Context, p Project) (Project, error) {
	f.stored = append(f.stored, p)
	return p, nil
}

// fakeDisk has folders under other names, and what Git says about each.
type fakeDisk struct {
	folders      map[string]string
	repositories map[string]RepositoryInspection
}

func (f fakeDisk) CheckFolder(path string) (string, error) {
	if folder, ok := f.folders[path]; ok {
		return folder, nil
	}
	return "", &UnusableFolderError{Message: "There is no folder."}
}

func (f fakeDisk) InspectRepository(_ context.Context, folder string) (RepositoryInspection, error) {
	return f.repositories[folder], nil
}
