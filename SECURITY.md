# Security policy

## Report a problem

Use GitHub [private vulnerability reporting](https://github.com/ywy50/gust/security/advisories/new) with `gust version` output, reproduction steps, and impact—excluding private source, hostnames, and credentials. If private reporting is unavailable, open an issue requesting private contact without details.

Only the newest release receives fixes; older releases are not patched separately.

## What counts

Enrolled workers are trusted, so malicious workers are out of scope (see [trust model](docs/architecture/trust.md)). In-scope vulnerabilities include:

- a project causing Gust to use an unenrolled worker
- a worker reading a file undeclared by the job
- another local user accessing the session socket or cache
- accepting a damaged or stale result as valid
- an update installing an unverified file
