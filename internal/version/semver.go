package version

type stub struct{}

func (stub) Valid(string) bool       { return false }
func (stub) Compare(a, b string) int { return 0 }
func (stub) Prerelease(string) bool  { return false }
func (stub) Line(string) string      { return "" }

// SemVer is the order used by npm and crates.io.
func SemVer() Scheme { return stub{} }

// GoMod is SemVer with the leading "v" that Go modules require.
func GoMod() Scheme { return stub{} }

// PEP440 is the order used by PyPI.
func PEP440() Scheme { return stub{} }

// Gem is the order used by RubyGems.
func Gem() Scheme { return stub{} }

// Composer is the order used by Packagist.
func Composer() Scheme { return stub{} }
