package app

import (
	"context"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// Accounts reports which account an environment's session is signed in to.
//
// An error means the session could not be asked: no profile by that name, or a
// session that has expired. It is never "signed in to another account"; that
// is a successful answer the caller compares.
type Accounts interface {
	Account(ctx context.Context, env domain.Environment) (string, error)
}
