package infra

import (
	"context"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
	"github.com/apsdsm/joka/internal/providers"
	awsprovider "github.com/apsdsm/joka/internal/providers/aws"
)

// AWSAccounts asks AWS which account an environment's profile is signed in
// to. The project file's environments are AWS-shaped (aws_profile, account,
// region), so this adapter is the one place that turns one into the identity
// provider's parameters.
type AWSAccounts struct{}

// Account returns the account id the environment's profile is signed in to.
func (AWSAccounts) Account(ctx context.Context, env domain.Environment) (string, error) {
	identity, err := providers.LookupIdentity(awsprovider.Name)
	if err != nil {
		return "", err
	}

	return identity.Account(ctx, map[string]string{
		awsprovider.ParamProfile: env.Profile,
		awsprovider.ParamRegion:  env.Region,
	})
}
