package aws

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/apsdsm/joka/internal/providers"
)

func init() {
	providers.RegisterIdentity(Name, STSIdentity{})
}

// STSIdentity reports the AWS account a profile is signed in to, by asking STS
// who the caller is. The call needs no permission beyond a valid session, so it
// also tells an expired SSO session apart from a wrong account.
type STSIdentity struct{}

// Account returns the account id of the session the params select.
func (STSIdentity) Account(ctx context.Context, params map[string]string) (string, error) {
	cfg, err := loadConfig(ctx, params)
	if err != nil {
		return "", err
	}

	out, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", fmt.Errorf("asking AWS which account %s is signed in to: %w", describeAccount(params), err)
	}
	if out.Account == nil {
		return "", fmt.Errorf("AWS returned no account for %s", describeAccount(params))
	}

	return *out.Account, nil
}
