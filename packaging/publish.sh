#!/bin/sh
# Publishes the packages GitHub built and tried out for the newest commit on
# main. They go to the website repository, which makes a release of them.
#
# For a new version: change VERSION, push main, wait for the build to pass, run this.
# Usage: packaging/publish.sh [owner/website-repo]
set -eu
cd "$(dirname "$0")/.."
to=${1:-$(git remote get-url origin | sed -E 's|\.git$||; s|.*[/:]([^/]+/[^/]+)$|\1|')-website}
git fetch -q origin main
commit=$(git rev-parse FETCH_HEAD)
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
git clone -q --depth 1 --single-branch -b packages "$(git remote get-url origin)" "$dir"
[ "$(git -C "$dir" log -1 --format=%s)" = "Packages of $commit" ] || { echo "the build of the newest commit has not passed yet" >&2; exit 1; }
(cd "$dir" && sha256sum -c --quiet SHA256SUMS)
version=$(cat "$dir/VERSION")
name=$(git log -1 --format=%an "$commit") email=$(git log -1 --format=%ae "$commit")
rm -rf "$dir/.git"
mkdir -p "$dir/.github/workflows"
cp packaging/website-release.yml "$dir/.github/workflows/release.yml"
echo '{ "git": { "deploymentEnabled": false } }' >"$dir/vercel.json" # downloads are not a website
git -C "$dir" init -q -b downloads
git -C "$dir" add -A
git -C "$dir" -c user.name="$name" -c user.email="$email" commit -qm "Quire $version"
# The branch only ever holds the newest files, so it is replaced each time.
git -C "$dir" push -f "https://github.com/$to.git" downloads
echo "Sent Quire $version to $to. The release appears there in about a minute."
