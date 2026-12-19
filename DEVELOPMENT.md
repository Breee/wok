## Development and releases

Run `make check` and `make validate` before submitting changes. Releases provide
Linux amd64 and arm64 binaries, example configuration, licenses, and SHA-256
checksums. The release workflow runs tests before publishing and is triggered
by `v*` semantic-version tags. It also checks for releasable changes every
Monday at 08:00 UTC, creates a patch release when changes exist, and does
nothing when there are none. Maintainers can start it manually with a patch,
minor, major, or prerelease bump.

## Security

Review plans and privileged hooks before applying them. Keep private Vault
configuration and state out of commits. WOK does not provision YubiKeys or
replace existing encrypted data. Report vulnerabilities privately through
GitHub security advisories rather than including secrets in public issues.
