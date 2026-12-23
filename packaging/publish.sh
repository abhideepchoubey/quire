#!/bin/sh
# Publishes the files GitHub built for the newest commit on main. They go to the
# website repository, which makes a release of them. Needs git, and gh signed in.
#
# For a new version: change VERSION, push main, wait for the build to pass, run this.
set -eu
cd "$(dirname "$0")/.."
from=$(git remote get-url origin | sed -E 's|\.git$||; s|.*[/:]([^/]+/[^/]+)$|\1|')
to=${1:-$from-website}
version=$(cat VERSION)
git fetch -q origin main
commit=$(git rev-parse FETCH_HEAD)
run=$(gh run list -R "$from" -w build -c "$commit" -s success -L 1 --json databaseId -q '.[0].databaseId' 2>/dev/null ||
	gh api "repos/$from/actions/runs?head_sha=$commit&status=success" -q '.workflow_runs[0].id')
[ -n "$run" ] || { echo "the build of $commit has not passed yet" >&2; exit 1; }
[ "$(git show "$commit:VERSION")" = "$version" ] || { echo "push the new VERSION first" >&2; exit 1; }
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
gh run download "$run" -R "$from" -n linux-windows -D "$dir"
gh run download "$run" -R "$from" -n mac -D "$dir"
(cd "$dir" && rm -f SHA256SUMS && { sha256sum *.tar.gz *.zip *.exe *.dmg 2>/dev/null || shasum -a 256 *.tar.gz *.zip *.exe *.dmg; } >SHA256SUMS)
echo "$version" >"$dir/VERSION"
mkdir -p "$dir/.github/workflows"
cp packaging/website-release.yml "$dir/.github/workflows/release.yml"
name=$(git log -1 --format=%an "$commit") email=$(git log -1 --format=%ae "$commit")
git -C "$dir" init -q -b downloads
git -C "$dir" add -A
git -C "$dir" -c user.name="$name" -c user.email="$email" commit -qm "Quire $version"
# The branch only ever holds the newest files, so it is replaced each time.
git -C "$dir" push -f "https://github.com/$to.git" downloads
echo "Pushed Quire $version to $to. The release appears there in about a minute."
