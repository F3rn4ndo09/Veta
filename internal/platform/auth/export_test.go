package auth

// SetVerifier replaces the password verifier (tests only).
func (a *Authenticator) SetVerifier(f func(pw, encoded string) (bool, bool, error)) { a.verify = f }
