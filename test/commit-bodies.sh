#!/usr/bin/env bash
# The body of every commit a person wrote wraps at 100 characters.
#
#   bash test/commit-bodies.sh <from> [<to>]
#
# commitlint leaves body-max-line-length off on purpose (commitlint.config.js):
# a squash or a dependency bot writes bodies that do not wrap, and a cap there
# would refuse them on main, after the merge, where nothing can be amended. So
# the cap is held here instead, where a commit can still be fixed: guards runs
# this on a pull request's own commits, never on a push to main and never on a
# Renovate branch, whose commits carry a member's identity and so cannot be
# told apart by their author.
#
# Every line after the first is read, the message as written (%B): a long line
# right under the subject, with no blank line between, is folded into %s by
# git and would be in no body. Merge commits are passed over: their message
# is git's. A line holding no space - a URL, a path - cannot be wrapped, and
# passes whatever its length. Characters are counted, not bytes.
#
# Exit status: 0 every body wraps, 1 a line is too long, 2 the range could not
# be read. The last is not a pass.
set -u
export LC_ALL=C.UTF-8
max=100
from=${1:-}
to=${2:-HEAD}
[ -n "$from" ] || { echo "usage: $0 <from> [<to>]" >&2; exit 2; }
shas=$(git rev-list --no-merges "$from..$to") || { echo "could not read $from..$to" >&2; exit 2; }
found=0 n=0
for sha in $shas; do
  n=$((n + 1))
  body=$(git log -1 --format=%B "$sha") || { echo "could not read $sha" >&2; exit 2; }
  body=$(printf '%s\n' "$body" | tail -n +2)
  i=1
  while IFS= read -r line; do
    i=$((i + 1))
    if [ "${#line}" -gt "$max" ] && [[ $line == *' '* ]]; then
      echo "::error::$(git log -1 --format='%h %s' "$sha"): message line $i is ${#line} characters, more than $max"
      found=1
    fi
  done <<< "$body"
done
[ "$found" = 0 ] && echo "ok   every body line of the $n commits in $from..$to wraps at $max"
exit "$found"
