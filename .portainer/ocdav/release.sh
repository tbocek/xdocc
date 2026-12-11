#!/usr/bin/env bash
#
# Cut a release. Versions count up one at a time - v1, v2, v3 - so a release
# needs no decision about what to call it, and there is nothing to pass: this
# tags the next number.
#
# There is nothing to build: this is a Caddy module, and xcaddy compiles it from
# source. What a release has to be sure of is that the commit passes the tests,
# so this tags the checked-out commit, pushes the tag, and waits for the test
# workflow on it, so you learn here whether the release is good rather than by
# looking later.
#
# Each version is tagged twice: vN is the version, and v1.N.0 is the same commit
# under a name Go's module system accepts, which is what xcaddy resolves. The
# major stays 1 and only the minor counts up, because xcaddy imports the package
# only to register the module with Caddy - there is no Go API anyone builds
# against, so there is never a v2 to declare, and the module path never has to
# carry one. (v0.1.0 predates this scheme; v1.1.0 sorts above it.)
#
# Needs: git, curl, jq.

set -euo pipefail

readonly SLUG="tbocek/caddy-ocdav"
readonly WORKFLOW="test.yml"
readonly RETRIES=40
readonly SLEEP=15

die() { printf '\033[31merror:\033[0m %s\n' "$*" >&2; exit 1; }
step() { printf '\033[1m==>\033[0m %s\n' "$*"; }

cd "$(dirname "${BASH_SOURCE[0]}")"

[[ $# -eq 0 ]] || die "the next version comes from the tags, there is nothing to pass"
for cmd in git curl jq; do
	command -v "${cmd}" >/dev/null || die "${cmd} is not installed"
done
[[ -z "$(git status --porcelain)" ]] ||
	die "the working tree is not clean, commit or stash first"

BRANCH="$(git symbolic-ref --quiet --short HEAD)" ||
	die "HEAD is detached, check out the branch you release from"
readonly BRANCH

# ---------------------------------------------------------------- version

# the next version is one past the highest that exists anywhere
git fetch --tags --quiet origin

# The branch is pushed at the end, so it has to be able to go: anything on
# origin that is not here would make that push fail after the tag is out.
if git rev-parse -q --verify "refs/remotes/origin/${BRANCH}" >/dev/null; then
	git merge-base --is-ancestor "origin/${BRANCH}" HEAD ||
		die "origin/${BRANCH} has commits that ${BRANCH} does not, pull first"
fi

# There is no release commit, the tag goes on HEAD as it is - so a commit that
# was released already would just get a second number for the same code.
RELEASED="$(git tag --points-at HEAD | grep -x 'v[0-9]\+' || true)"
[[ -z "${RELEASED}" ]] ||
	die "HEAD is already released as ${RELEASED//$'\n'/, }, commit something first"

# Highest by number, not by history: "git describe" answers with whatever tag
# is nearest, which is the wrong one if a tag was ever made out of order.
# "|| true" so that no tags at all is an empty answer and not a failure.
PREVIOUS="$(git tag -l 'v[0-9]*' | grep -x 'v[0-9]\+' | sort -V | tail -1 || true)"
PREVIOUS="${PREVIOUS:-v0}"
# 10# so that a v08 is eight and not a bad octal number
readonly VERSION="v$((10#${PREVIOUS#v} + 1))"
# the release number is the minor version: v3 is v1.3.0, v10 is v1.10.0
readonly SEMVER="v1.${VERSION#v}.0"

for tag in "${VERSION}" "${SEMVER}"; do
	if git rev-parse -q --verify "refs/tags/${tag}" >/dev/null; then
		die "tag ${tag} already exists"
	fi
done

# ---------------------------------------------------------------- tag

# The tag only. Pushing it sends the commit as well, so the workflow can test
# it, but it leaves ${BRANCH} where it was, and there is no ${SEMVER} yet - a
# test run that fails leaves nothing for Go to find.
step "tagging ${VERSION}"
git tag -a "${VERSION}" -m "caddy-ocdav ${VERSION}"
git push --quiet origin "${VERSION}"

# ---------------------------------------------------------------- wait

# Poll with as few API calls as possible: the unauthenticated GitHub API allows
# only 60 requests/hr per IP. So one call every ${SLEEP}s for the run status,
# and on a rate limit we abort loudly.
SHA="$(git rev-list -n1 "${VERSION}")"
RUNS_URL="https://api.github.com/repos/${SLUG}/actions/workflows/${WORKFLOW}/runs?head_sha=${SHA}&event=push"
TAG_URL="https://github.com/${SLUG}/tree/${VERSION}"

# gh_get URL: sets GH_BODY from the response. Aborts the whole script on a rate
# limit (403/429), any other error answer, or an unreachable API, rather than
# masking it as "not ready". A GITHUB_TOKEN in the environment raises the limit
# from 60/hr to 5000/hr, which matters because one release costs up to 40 calls
# of the 60.
GH_BODY=""
gh_get() {
	local out code auth=()
	[[ -n "${GITHUB_TOKEN:-}" ]] && auth=(-H "Authorization: Bearer ${GITHUB_TOKEN}")
	out="$(curl -sSL "${auth[@]}" -w $'\n%{http_code}' "$1")" ||
		die "the GitHub API is unreachable"
	code="${out##*$'\n'}"
	GH_BODY="${out%$'\n'*}"
	if [[ "${code}" == "403" || "${code}" == "429" ]]; then
		printf '\033[33mwarning:\033[0m %s is pushed, but %s is not, see %s\n' "${VERSION}" "${SEMVER}" "${TAG_URL}" >&2
		die "GitHub API rate limit reached (HTTP ${code}): over the 60 requests/hr unauthenticated limit"
	fi
	[[ "${code}" == "200" ]] || die "the GitHub API answered HTTP ${code} for $1"
}

# A push of ${BRANCH} may have tested this commit already, so of the runs on
# this commit, the one to look at is the one the tag push started.
step "waiting for the tests of ${SHA:0:8}"
conclusion=""
run_url=""
for ((i = 1; i <= RETRIES; i++)); do
	gh_get "${RUNS_URL}"
	run="$(jq -c --arg tag "${VERSION}" \
		'[.workflow_runs[] | select(.head_branch == $tag)][0] // {}' <<<"${GH_BODY}" 2>/dev/null || echo '{}')"
	conclusion="$(jq -r '.conclusion // "pending"' <<<"${run}")"
	run_url="$(jq -r '.html_url // ""' <<<"${run}")"
	case "${conclusion}" in
	success) break ;;
	failure | cancelled | timed_out | startup_failure)
		die "the tests did not pass (${conclusion})${run_url:+, see ${run_url}} - ${VERSION} stays a tag without ${SEMVER}, so Go never sees it, and the next release is the number after it"
		;;
	esac
	printf '    not finished yet (%d/%d) ...\n' "${i}" "${RETRIES}"
	sleep "${SLEEP}"
done
[[ "${conclusion}" == "success" ]] ||
	die "the tests are still not finished after $((RETRIES * SLEEP))s (last status: ${conclusion:-unknown}), see ${run_url:-${TAG_URL}}"

# ---------------------------------------------------------------- publish

step "pushing ${BRANCH}"
git push --quiet origin "${BRANCH}"

# Only now: the Go module proxy keeps a version forever once it has seen it,
# so this name goes out only for a commit that passed the tests.
step "tagging ${SEMVER}, the name xcaddy resolves"
git tag -a "${SEMVER}" -m "caddy-ocdav ${VERSION}"
git push --quiet origin "${SEMVER}"

step "done: ${VERSION} is out"
echo "    ${TAG_URL}"
echo "    xcaddy build --with github.com/${SLUG}@${SEMVER}"
