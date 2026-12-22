package domain

// Environment is one deploy target the project file names, such as test or
// prod, and the cloud session that reaches it.
type Environment struct {
	Name string
	// Profile is the AWS shared-config profile every task in this environment
	// runs with.
	Profile string
	// Account is the account the profile must be signed in to. `joka env`
	// refuses to run any task when the session reports another one.
	Account string
	Region  string
}
