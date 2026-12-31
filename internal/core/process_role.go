package core

import "context"

// ProcessLogins is part of the reviewed configuration. Database
// provisioning and the live permission for each login remain separate.
type ProcessLogins struct {
	API       string `json:"api"`
	Tasks     string `json:"tasks"`
	Publisher string `json:"publisher"`
}

type ProcessRole string

const (
	Combined         ProcessRole = ""
	APIProcess       ProcessRole = "api"
	TaskProcess      ProcessRole = "tasks"
	PublisherProcess ProcessRole = "publisher"
)

func (p ProcessLogins) Valid() bool {
	return ValidPoolLogin(p.API) && ValidPoolLogin(p.Tasks) && ValidPoolLogin(p.Publisher) &&
		p.API != p.Tasks && p.API != p.Publisher && p.Tasks != p.Publisher
}

func (p ProcessLogins) Role(login string) (ProcessRole, error) {
	if !p.Valid() {
		return Combined, ErrPoolLogin
	}
	switch login {
	case p.API:
		return APIProcess, nil
	case p.Tasks:
		return TaskProcess, nil
	case p.Publisher:
		return PublisherProcess, nil
	default:
		return Combined, ErrPoolLogin
	}
}

// ProcessRole is derived once from session_user and pinned to the
// configuration version. It cannot be selected by a job, model or flag.
func (s *Store) ProcessRole() ProcessRole { return s.process }
func (s *Store) HandlesTasks() bool {
	return s.process == Combined || s.process == TaskProcess && s.pins != nil
}
func (s *Store) HandlesPublication() bool {
	return s.process == Combined || s.process == PublisherProcess && s.pins != nil
}

func (s *Store) processFor(ctx context.Context, deployments []Deployment) (ProcessRole, error) {
	for _, d := range deployments {
		if d.ProcessLogins == nil {
			continue
		}
		if len(deployments) != 1 || d.Demo || s.poolTag == "shared" || s.poolTag == "" {
			return Combined, ErrPoolLogin
		}
		var login string
		if err := s.Pool.QueryRow(ctx, "SELECT session_user").Scan(&login); err != nil {
			return Combined, err
		}
		role, err := d.ProcessLogins.Role(login)
		if err != nil {
			return Combined, err
		}
		if role != s.process {
			return Combined, ErrPoolLogin
		}
		if err = s.CheckPool(ctx, login, deployments, true); err != nil {
			return Combined, err
		}
		return role, nil
	}
	if s.process != Combined {
		return Combined, ErrPoolLogin
	}
	return Combined, nil
}
