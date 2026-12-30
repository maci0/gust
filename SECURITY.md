# Security policy

## Report a problem

Use [private vulnerability reporting](https://github.com/ywy50/gust/security/advisories/new) on GitHub. Include the output of `gust version`, the steps and the impact. Remove private source code, host names and credentials. If GitHub does not offer a private report, open an issue that asks for a private contact and leaves out the details.

Fixes go into the newest release. Older releases are not patched separately.

## What counts

Gust trusts the workers you enroll, so a malicious worker is outside its protection. The [trust model](docs/architecture/trust.md) explains the boundaries. These are examples of real vulnerabilities:

- a project makes Gust use a worker you did not enroll
- a worker reads a file that the job did not declare
- another local user reaches the session socket or the cache
- a damaged or stale result is accepted as valid
- an update installs a file that fails verification
