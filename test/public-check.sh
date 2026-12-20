#!/usr/bin/env bash
# Refuse a reference that a reader of this public repository cannot follow.
#
#   bash test/public-check.sh tree              every tracked file, this one
#                                               included - its name and its content
#   bash test/public-check.sh commits <range>   every commit message in a git range
#   bash test/public-check.sh message <label>   the text on stdin - a pull
#                                               request's title and description
#   bash test/public-check.sh comment <label>   the text on stdin - a comment
#                                               about to be posted on an issue
#                                               or a pull request
#   bash test/public-check.sh labels [repo]...  every label's name and
#                                               description, of each owner/repo
#                                               given or else of each public
#                                               repository of this one's owner
#   bash test/public-check.sh comments [repo]... every comment, review comment
#                                               and review body already
#                                               published on each owner/repo
#                                               given or else on each public
#                                               repository of this one's owner
#   bash test/public-check.sh --self-test       prove every scan can fail, then stop
#
# What it refuses: the names of the organization's private repositories and
# documents, and the name of the prototype this console was migrated from -
# spelt with a hyphen, an underscore, a space or nothing between their words,
# in any case - and identifiers from its private decision and fix registers: a
# D, O or FX, a hyphen and a number, in any case - and, in capitals only, the
# private recommendations (`R`, a hyphen and a number) and review comments
# (`C`, a number, a dot and a number, or `C` and a number after an issue
# number). A reference nobody outside
# can open is worse than none, because it reads like evidence. The prototype's
# name is refused because this console carries none of it: the rule is this
# repository's own, so it is built in rather than left to a variable.
#
# Two names are deliberately not refused here. The extras' contract is named
# `kubetower-extra` on legitimate lines of the code, so refusing it would refuse
# the contract itself. And the server-mode threat model is a public document of
# this tree, so its name is an ordinary link; if that document ever moves out,
# its name goes back into the list below and into the self-test's.
#
# Every scan also refuses the organization's working rules cited by number
# (`R` and 1 to 6, in capitals), which nobody outside can read - in the tree
# everywhere but the value of a CI job's `name:` in a workflow's YAML, where
# the jobs are named after them. A comment also refuses the word `agent` for whoever did
# the work: a comment is a person's, and says what was done, not what did it.
#
# One allowance, in messages only: a line that does nothing but close an issue
# on the private documentation repository - `Closes <that repository>#58`,
# optionally with the organization in front. That is the one place a private
# issue may be named, because it is how the loop back to it closes. A file in
# the tree gets no allowance, and neither does a Closes line carrying anything
# else.
#
# Why messages as well as the tree: this repository squash-merges with the pull
# request's title and description as the commit message, so the description is
# published on `main` exactly as a file is. The commit messages of the branch
# do not reach `main`, but they stay readable on the pull request for good.
#
# The names are assembled from pieces below, so that this file does not spell
# what it refuses - the tree scan reads it like any other file and excludes
# nothing. A pattern the operator does not want to publish at all can be added
# through the PUBLIC_CHECK_EXTRA environment variable, which the workflow fills
# from a repository secret of the same name when one exists (a secret, so the
# patterns are masked in public logs; a fork's pull request runs without them).
#
# A binary file - one git marks binary, or whose first 8000 bytes hold a NUL,
# the test git itself uses - is checked by its path, not by its bytes: the
# compressed data of a screenshot spells a short identifier by chance often
# enough to fail a pull request for nothing. What a binary file can say in
# words is read instead where the format keeps words: a PNG's tEXt and
# uncompressed iTXt chunks are scanned like a file, and a PNG carrying text this
# script cannot read (zTXt, a compressed iTXt, or a chunk that runs past the end)
# is refused. Other binary formats are taken on their path alone.
#
# Exit status: 0 clean, 1 a reference was found, 2 the scan itself failed. The
# last is not a pass: a scan that could not read is a scan that saw nothing.
set -u

self="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"

# Each private name with its words joined by ':', which no separator below
# matches - so neither this list nor the pattern built from it is a hit.
words='kubetower:docs claude:work claude:plugins claude:global claude:kubetower kube:deck'
sep='[-_ ]?'
names=''
for w in $words; do
  p="${w//:/$sep}"
  # The docs repository's old name, but not the assistant's own working
  # directory, `claude-workspace`, a name the console uses on purpose.
  [ "$w" = claude:work ] && p="$p([^s]|$)"
  names="${names:+$names|}$p"
done
ids='\b(D|O|FX)-[0-9]+\b'
# Case-sensitive: `r-2` or `c1.2` in lower case is ordinary text far more often.
# Each alternative is anchored so that what only looks like one passes: a
# hyphenated name before a recommendation, path data (a C, a decimal, a space
# and a number) after a review comment. A rule number is `rules`' below.
review='(^|[^-[:alnum:]])R-[0-9]+\b|\bC[0-9]+\.[0-9]+([^0-9 ]|$| [^0-9])|\(#[0-9]+[,;] ?C[0-9]+|#[0-9]+ C[0-9]+\b'
extra="${PUBLIC_CHECK_EXTRA:-}"
# The working rules by number (case-sensitive), in the shapes a citation takes.
# A bare `R2` is ordinary far more often - a storage bucket, an instance family,
# a certificate authority's `CN=R3`, a resistor - so only these. One shape per
# entry, so the self-test can plant each on its own.
r='R[1-6]'
q='(`|\*\*)?'                                # `Rn` or **Rn**
ws='[[:space:]]+'
# ci WORDS: each letter as a two-case class, so a verb matches in any case
# while the rule number itself stays case-sensitive.
ci() { local w=$1 o='' c i; for ((i = 0; i < ${#w}; i++)); do c=${w:i:1}
  if [[ $c == [a-z] ]]; then o+="[$c${c^}]"; else o+="$c"; fi; done; printf '%s' "$o"; }
nt="[nN]('|’)[tT]"                              # isn't, doesn't, with ' or ’, any case; no multibyte in a bracket
rule_alts=(
  "\\($r\\b"                                # (Rn
  "\\b$r ?§"                                  # Rn §5
  "\\b$r:"                                    # Rn: the merge
  "\\b$r('|’)s\\b"                          # Rn's gate
  "\\b$r(, | and | or | to |/|-|–|—)$r\\b"  # Rn and Rm, Rn/Rm, Rn-Rm
  "\\b$r (-|–|—) "                            # Rn - attribution
  "\\b(as|under|per|see|by|violates|breaks|breaking|according to|cf\\.) $r\\b"
  "\\b[Rr]ules? $r\\b"                        # rule Rn, per rule Rn
  "\\b$r$q (forbids|requires|says|asks|states|allows|permits|prohibits|mandates|demands|wants|binds|governs|applies)\\b"
  "\\b$r$q$ws($(ci '(does|did|has|have|had)')($nt|$ws$(ci not))?$ws)?($(ci '(still|now|not|no longer|yet|always|never|also|really|quite|being)')$ws)*$(ci '(holds?|held|stands|covers)')([[:space:]]*([.,;:!)]|$)|$ws$(ci '(here|there|true|again|for)')\\b)"
  "\\b$r$q$ws($(ci '(is|was|are|were)')($nt)?|$(ci '(stays|remains)')|$(ci '(has|have|had)')($nt)?$ws($(ci '(still|now|not|no longer|yet|fully|always|never|also|really|quite)')$ws)*$(ci been))$ws($(ci '(still|now|not|no longer|yet|fully|always|never|also|really|quite|being)')$ws)*$(ci '(met|satisfied|respected|followed|kept|broken|violated|enforced)')\\b"
  "\\b$r$q\\.([[:space:]]|$)"                    # checked Rn.
  "\\b$r \\(([Aa]ttribution|[Cc]ommits|[Ss]essions|[Ii]ssues|[Ww]ork items|[Dd]one|[Bb]ranches)\\)"
)
rules=$(IFS='|'; printf '%s' "${rule_alts[*]}")
# The tree's one exception: a CI job's `name:` line in a workflow, where the
# jobs are named after the rules they check. A job's keys sit at exactly four
# spaces in these workflows; a step's, a `with:`'s or a script's lines sit
# deeper. Only the value is passed over: a comment after it, behind a space or
# a tab as YAML has it, is scanned.
tab=$'\t'
job_name="^    name:([^ $tab]|[ $tab]+[^ $tab#])*"
# Who did the work, in comments only: an agent named as one - `the agent`,
# `Dana's agent`, `our agents`, `by-agent`, `an AI agent`, `agent-written`,
# `Agents` opening a sentence - not a product's agent (`the Datadog agent`),
# `agent-based`, `monitoring agents` or the `User-Agent` header.
b='(^|[^-[:alnum:]])'
end='([^-[:alnum:]]|$)'
doer_alts=(
  "$b(an?|the|my|our|this|that|each|one|another) agents?$end"
  "[[:alnum:]]('|’)s agents?$end"
  "${b}by-agent$end"
  "$b(ai|coding) agents?$end"
  "${b}agents?-(written|authored|made|generated|produced|opened|created|assisted)$end"
  "(^[[:space:]>*-]*|[.!?:][[:space:]]+)agents$end"
  "${b}by [[:alnum:]_.-]+('|’)s sessions?$end"
)
doer=$(IFS='|'; printf '%s' "${doer_alts[*]}")
# Who approved, in every mode: the maintainers by first name, in pieces like
# the private names above. A decision, a go or a review credited to one of
# them narrates the private process under a person's name; a login
# (`@name1234`) is not a first name and passes.
people='Tho:mas Nico:las'
who=''
for w in $people; do who="${who:+$who|}${w//:/}"; done
# A name glued to a hyphen or an underscore (a `dana-thomas` slug) is not a
# name: each one is anchored like the doer shapes below. Any run of white
# space, a line break included, may stand between the words: match() reads
# each line joined to the next for these.
nb='(^|[^-_[:alnum:]])'
ne='([^-_[:alnum:]]|$)'
sp='[[:space:]]+'
person_alts=(
  "\\b(approved|validated|okayed|signed${sp}off|decided|asked|requested|agreed|accepted|confirmed|chosen|taken|answered|merged)${sp}by${sp}($who)$ne"
  "$nb($who)('|’)s${sp}(sessions?|agents?|call|decision|approval|go|ok|okay|word|answer|request|review|captures?|machine|server|drive|share|pr|prs|pull${sp}requests?)\\b"
  "$nb($who)${sp}(approved|decided|validated|asked|agreed|okayed|signed${sp}off|chose|wants|answered|merged)\\b"
  "\\bper${sp}($who)$ne"
)
person=$(IFS='|'; printf '%s' "${person_alts[*]}")
# Where the captures are kept, in any case: a capture or a binary placed on
# the maintainers' NAS, or a folder, path or directory of the NAS named as a
# place. A NAS as storage - a PersistentVolume, a backup target, files over
# NFS, a build cache, recordings on a volume - is ordinary, and so is a
# drive-sharing product: the nouns are what a person drops on a share, not
# what a system keeps on storage, read up to 60 characters before it.
held="(captures?|screenshots?|screen${sp}recordings?|binar(y|ies)|installers?|apks?|aabs?|executables?|exes?)"
share_alts=(
  "\\b$held\\b[^.!?]{0,60}\\b(on|to|onto|in|into|from|under)${sp}the${sp}nas\\b"
  "\\bnas${sp}(folder|path|directory)s?\\b"
)
share=$(IFS='|'; printf '%s' "${share_alts[*]}")
# A Windows share's UNC path (two backslashes or more, a host, a backslash or
# more, a share - Markdown doubles each one), and its long form
# (`\\?\UNC\host\share`), in prose only - a commit message, a pull request, a
# comment or a label: the code has UNC paths of its own, in tests of Windows
# path handling. After a space, punctuation or a word and its colon
# (`see:\\host\share`); not after a letter, a digit, `.`, `%` or `$`, where
# the backslashes are a JSON escape (`a\\nb`), a registry key's
# (`HKLM\\SOFTWARE\\x`), or a relative or variable path's
# (`.\\scripts\\x`, `%APPDATA%\\x`, `${HOME}\\x`). The host starts with a letter or a
# digit: `\\.\pipe\docker_engine` is a local pipe, not a share.
unc='(^|[^[:alnum:].%$}\])\\{2,}([?.]\\+UNC\\+)?[[:alnum:]][[:alnum:]._-]*\\+[[:alnum:]._$-]+'
# A drive's path, whole - one letter and a colon after anything but a letter
# or a digit, then its parts (`C:\\Users\\x\\AppData\\f.yaml`, written for a
# JSON string, `C:\\Program Files (x86)\\x`) - is taken out first, as the
# placeholder hosts are. A part never runs past a space or a colon into
# backslashes, nor through a lone letter (the next drive's): `C:\\x then
# \\host\share` still reads the share, and `C:\\x, then D:\\y\\z` two drives.
unc_drive='(^|[^[:alnum:]])[[:alpha:]]:(\\+[^[:space:]:"`'"'"'\]+([[:space:]]+[^[:space:]:"`'"'"'\]{2,})*)+'
# The conventional placeholder hosts of documentation and of a review talking
# about UNC paths are taken out first: `\\server\share` names nobody's share.
unc_placeholder='\\{2,}([?.]\\+UNC\\+)?(server|host|srv|computer|machine|[[:alnum:]-]+\.example)\\+'
# A host on a 192.168 network. The allow-list is the network addresses, whose
# last part is 0 (`192.168.0.0/16`, a CIDR's base); a fixture uses a
# documentation address instead (`192.0.2.0/24`, RFC 5737).
# The same host written with dashes, as an EC2 or a node name spells it
# (`ip-192-168-x-y`), is refused too.
lan='\b192\.168\.[0-9]{1,3}\.0*[1-9][0-9]{0,2}\b|\b192-168-[0-9]{1,3}-0*[1-9][0-9]{0,2}\b'

# A daemon is restarted, stopped or installed; a doer is not. Taken out of a
# comment before the doer is looked for: `restart the agent` on a node is a
# monitoring agent's.
daemon="\\b(re)?(start|stop|load|install|deploy|upgrade|kill|run|enable|disable|configure)(s|ed|ped|ing|ping)?[[:space:]]+(the|that|this|each|an?|one|another|our|my)[[:space:]]+agents?\\b"
# A session held by root or by a program is a terminal's, not a person's:
# taken out of a comment the same way before the doer is looked for.
program_session="\\bby[[:space:]]+(root|tmux|screen|zellij|byobu|ssh|sshd|bash|zsh|fish|sh|systemd|login|kubectl)('|’)s[[:space:]]+sessions?\\b"
# Set by the scan: `rules` for the tree, `rules` for messages and labels,
# `rules doer` for comments; `jobs` lets the tree pass a CI job's name.
strict=''

# The allowed Closes line, lower case because it is compared lower-cased.
docs_repo="${words%% *}"; docs_repo="${docs_repo//:/-}"
closes="^[[:space:]]*closes[[:space:]]+(thonicdev/)?${docs_repo}#[0-9]+[[:space:]]*\$"

# Blank every line that only closes a documentation issue, keeping the line
# numbers of the rest.
allow_closes() {
  local line
  while IFS= read -r line || [ -n "$line" ]; do
    if [[ ${line,,} =~ $closes ]]; then echo; else printf '%s\n' "$line"; fi
  done
}

# Print every matching line of stdin, prefixed with $1. With $2 = closes, a
# line that only closes a documentation issue is not read. Returns what grep
# returns: 0 when there was a match, 1 when there was none, 2 when it failed.
match() {
  local label=$1 allow=${2:-} input found=1 rc
  input=$(cat) || return 2
  [ "$allow" = closes ] && input=$(printf '%s\n' "$input" | allow_closes)
  local specs=("i:$names" "i:$ids" "s:$review" "p:$person" "i:$share" "s:$lan")
  [ -n "$extra" ] && specs+=("s:$extra")
  [[ " $strict " == *" rules "* ]] && specs+=("r:$rules")
  [[ " $strict " == *" doer "* ]] && specs+=("d:$doer")
  [[ " $strict " == *" prose "* ]] && specs+=("u:$unc")
  for spec in "${specs[@]}"; do
    local flags=-nE text=$input
    case ${spec%%:*} in
      i) flags=-niE ;;
      # A CI job's name, in a workflow only, may carry its rule's number.
      r) [[ " $strict " == *" jobs "* ]] && text=$(printf '%s\n' "$input" | sed -E "s/$job_name/    name:/") ;;
      u) text=$(printf '%s\n' "$input" | sed -E "s/$unc_drive/\\1/g; s/$unc_placeholder//Ig") ;;
      d) flags=-niE; text=$(printf '%s\n' "$input" | sed -E "s/$daemon//Ig; s/$program_session//Ig") ;;
      # Each line joined to the next one that is not blank, blank lines
      # between included, so a name after its verb on a later line is read;
      # the line number stays the first line's.
      p) flags=-niE; text=$(printf '%s\n' "$input" | awk '{ l[NR] = $0 } END {
           for (i = 1; i <= NR; i++) {
             t = l[i]; k = i + 1
             while (k <= NR && l[k] ~ /^[[:space:]]*$/) { t = t " " l[k]; k++ }
             if (k <= NR) t = t " " l[k]
             print t
           } }') ;;
    esac
    printf '%s\n' "$text" | grep $flags -e "${spec#*:}" | sed "s|^|$label:|"
    rc=${PIPESTATUS[1]}
    case $rc in
      0) found=0 ;;
      1) ;;
      *) echo "grep failed ($rc) on $label" >&2; return 2 ;;
    esac
  done
  return $found
}

# Fill `binary` with the tracked paths git calls binary: by its own content
# test (`i/-text`) or by the attribute (`binary`, `-text`) of .gitattributes.
declare -A binary=()
binary_paths() {
  local entry path attr value
  while IFS= read -r -d '' entry; do
    path=${entry#*$'\t'}
    [[ $entry == i/-text* ]] && binary[$path]=1
  done < <(git ls-files --eol -z)
  while IFS= read -r -d '' path && IFS= read -r -d '' attr && IFS= read -r -d '' value; do
    [ "$value" = set ] && binary[$path]=1
  done < <(git ls-files -z | git check-attr -z --stdin binary)
  return 0
}

# Whether the first 8000 bytes of $1 hold a NUL: git's own test, for a file
# that is not in the index as binary yet.
has_nul() {
  local all kept
  all=$(head -c 8000 "$1" | wc -c) || return 1
  kept=$(head -c 8000 "$1" | tr -d '\000' | wc -c) || return 1
  [ "$all" -ne "$kept" ]
}

# Print the words a PNG keeps: each tEXt and uncompressed iTXt chunk, its NUL
# separators as new lines. Returns 0 when every text chunk was read, 3 when one
# could not be (zTXt, a compressed iTXt, a chunk running past the end), 4 when
# $1 is not a PNG, 2 when it could not be read.
png_text() {
  local f=$1 size off=8 len type b kw flag
  size=$(wc -c < "$f") || return 2
  [ "$(head -c 8 "$f" | od -An -tx1 | tr -d ' \n')" = 89504e470d0a1a0a ] || return 4
  while [ "$off" -lt "$size" ]; do
    read -r -a b <<< "$(od -An -tu1 -j "$off" -N 4 "$f")"
    [ "${#b[@]}" -eq 4 ] || return 3
    len=$(( (b[0] << 24) | (b[1] << 16) | (b[2] << 8) | b[3] ))
    [ $((off + 12 + len)) -le "$size" ] || return 3
    type=$(od -An -c -j $((off + 4)) -N 4 "$f" | tr -d ' \n')
    case $type in
      tEXt) tail -c +$((off + 9)) "$f" | head -c "$len" | tr '\000' '\n'; echo ;;
      iTXt)
        # keyword NUL, then the compression flag.
        kw=$(tail -c +$((off + 9)) "$f" | head -c "$len" | tr '\000' '\n' | head -n 1 | wc -c)
        [ "$kw" -lt "$len" ] || return 3
        flag=$(od -An -tu1 -j $((off + 8 + kw)) -N 1 "$f" | tr -d ' \n')
        [ "$flag" = 0 ] || return 3
        tail -c +$((off + 9)) "$f" | head -c "$len" | tr '\000' '\n'; echo ;;
      zTXt) return 3 ;;
      IEND) return 0 ;;
    esac
    off=$((off + 12 + len))
  done
  return 0
}

tree() {
  local files hit=0 rc skipped=0
  # Every tracked file, with no path left out: a file the scan skips is a file
  # that publishes whatever it says.
  mapfile -d '' files < <(git ls-files -z) || return 2
  binary_paths || return 2
  if [ "${#files[@]}" -eq 0 ]; then
    echo "git ls-files returned no files - nothing was scanned" >&2
    return 2
  fi
  for f in "${files[@]}"; do
    # The path first: a file can publish a name by being called it.
    printf '%s\n' "$f" | match "file name $f"
    rc=$?
    [ $rc -eq 2 ] && return 2
    [ $rc -eq 0 ] && hit=1
    [ -f "$f" ] || continue
    if [ -n "${binary[$f]:-}" ] || has_nul "$f"; then
      skipped=$((skipped + 1))
      png_text "$f" | match "$f (PNG text)"
      rc=("${PIPESTATUS[@]}")
      case ${rc[0]} in
        0|4) ;;
        3) echo "$f: a PNG carrying text this scan cannot read (compressed or cut short)"; hit=1; continue ;;
        *) echo "could not read $f" >&2; return 2 ;;
      esac
      [ "${rc[1]}" -eq 2 ] && return 2
      [ "${rc[1]}" -eq 0 ] && hit=1
      continue
    fi
    case $f in
      # GitHub reads only the files directly in .github/workflows/.
      .github/workflows/*/*) match "$f" < "$f" ;;
      .github/workflows/*.yml|.github/workflows/*.yaml) strict="$strict jobs" match "$f" < "$f" ;;
      *) match "$f" < "$f" ;;
    esac
    rc=$?
    [ $rc -eq 2 ] && return 2
    [ $rc -eq 0 ] && hit=1
  done
  echo "scanned ${#files[@]} tracked files: every name, the content of the text files," \
    "and the PNG text of the $skipped binary ones" >&2
  return $hit
}

commits() {
  local range=$1 shas hit=0 rc
  shas=$(git rev-list "$range") || { echo "git rev-list $range failed" >&2; return 2; }
  if [ -z "$shas" ]; then
    # Empty is not clean: a range with nothing in it is usually a range that
    # was computed against a history the checkout does not have.
    echo "no commits in $range - nothing was scanned" >&2
    return 2
  fi
  for c in $shas; do
    git log -1 --format=%B "$c" > /dev/null || return 2
    git log -1 --format=%B "$c" | match "commit $(git rev-parse --short "$c")" closes
    rc=${PIPESTATUS[1]}
    [ $rc -eq 2 ] && return 2
    [ $rc -eq 0 ] && hit=1
  done
  echo "scanned $(printf '%s\n' "$shas" | wc -l | tr -d ' ') commit messages in $range" >&2
  return $hit
}

# Every label's name and description, of each repository given, or else of
# each public repository of the current one's owner: a label is shown to
# anyone who opens an issue or a pull request.
labels() {
  local repos=("$@") repo owner listed rows hit=0 rc n=0
  if [ ${#repos[@]} -eq 0 ]; then
    owner=$(gh repo view --json owner --jq .owner.login) || { echo "gh repo view failed" >&2; return 2; }
    # Into a variable first: a process substitution would hide gh's failure.
    listed=$(gh repo list "$owner" --visibility public --limit 1000 \
      --json nameWithOwner --jq '.[].nameWithOwner') || { echo "gh repo list $owner failed" >&2; return 2; }
    [ -n "$listed" ] && mapfile -t repos <<< "$listed"
    if [ ${#repos[@]} -eq 0 ]; then
      echo "no public repository of $owner listed - nothing was scanned" >&2
      return 2
    fi
  fi
  for repo in "${repos[@]}"; do
    rows=$(gh label list -R "$repo" --limit 1000 --json name,description \
      --jq '.[] | .name + "\t" + .description') || { echo "gh label list -R $repo failed" >&2; return 2; }
    # A repository always has labels: none is a read that saw nothing.
    if [ -z "$rows" ]; then
      echo "no labels listed on $repo - nothing was scanned" >&2
      return 2
    fi
    printf '%s\n' "$rows" | match "labels of $repo"
    rc=${PIPESTATUS[1]}
    [ $rc -eq 2 ] && return 2
    [ $rc -eq 0 ] && hit=1
    n=$((n + $(printf '%s\n' "$rows" | wc -l)))
  done
  echo "scanned $n labels of ${#repos[@]} repositories: ${repos[*]}" >&2
  return $hit
}

# Every comment already published on each repository given, or else on each
# public repository of the current one's owner, read as a comment is before
# it is posted: issue and pull-request comments, review comments on a diff,
# and the bodies of reviews (`pulls/<n>/reviews`), which neither of the
# other two lists. Each is scanned on its own and named by its URL.
comments() {
  local repos=("$@") repo owner listed hit=0 rc n=0 url body prs pr record
  if [ ${#repos[@]} -eq 0 ]; then
    owner=$(gh repo view --json owner --jq .owner.login) || { echo "gh repo view failed" >&2; return 2; }
    listed=$(gh repo list "$owner" --visibility public --limit 1000 \
      --json nameWithOwner --jq '.[].nameWithOwner') || { echo "gh repo list $owner failed" >&2; return 2; }
    [ -n "$listed" ] && mapfile -t repos <<< "$listed"
    if [ ${#repos[@]} -eq 0 ]; then
      echo "no public repository of $owner listed - nothing was scanned" >&2
      return 2
    fi
  fi
  local all
  for repo in "${repos[@]}"; do
    # Each record is its URL, a newline and its body, ended by a NUL. Into a
    # file first: a process substitution would hide gh's failure.
    all=$(mktemp) || return 2
    if ! gh api --paginate "repos/$repo/issues/comments?per_page=100" \
           --jq '.[] | .html_url + "\n" + (.body // "") + "\u0000"' > "$all" \
       || ! gh api --paginate "repos/$repo/pulls/comments?per_page=100" \
           --jq '.[] | .html_url + "\n" + (.body // "") + "\u0000"' >> "$all"; then
      echo "reading the comments of $repo failed" >&2; rm -f "$all"; return 2
    fi
    prs=$(gh api --paginate "repos/$repo/pulls?state=all&per_page=100" --jq '.[].number') \
      || { echo "listing the pull requests of $repo failed" >&2; rm -f "$all"; return 2; }
    for pr in $prs; do
      gh api --paginate "repos/$repo/pulls/$pr/reviews?per_page=100" \
        --jq '.[] | select((.body // "") != "") | .html_url + "\n" + .body + "\u0000"' >> "$all" \
        || { echo "reading the reviews of $repo#$pr failed" >&2; rm -f "$all"; return 2; }
    done
    while IFS= read -r -d '' record; do
      # gh ends each result with a newline, which lands before the next one.
      record=${record#$'\n'}
      url=${record%%$'\n'*}
      body=${record#*$'\n'}
      # A record that does not start with its URL was read out of step, and
      # every one after it would be named after the wrong comment.
      [[ $url == https://* ]] || { echo "a record of $repo does not start with its URL: '${url:0:80}'" >&2; rm -f "$all"; return 2; }
      [ -n "${body//[[:space:]]/}" ] || continue
      # The URL alone: the matching line would print the leak again, in a
      # log that may be public.
      printf '%s\n' "$body" | match "$url" > /dev/null
      rc=${PIPESTATUS[1]}
      [ $rc -eq 2 ] && { rm -f "$all"; return 2; }
      [ $rc -eq 0 ] && { hit=1; printf '%s\n' "$url"; }
      n=$((n + 1))
    done < "$all"
    rm -f "$all"
  done
  echo "scanned $n comments, review comments and review bodies of ${#repos[@]} repositories: ${repos[*]}" >&2
  return $hit
}

message() {
  local label=$1 allow=${2:-closes} text rc
  text=$(cat) || return 2
  # A title is never empty, so an empty message is a message that did not
  # arrive - an unset variable, a wrong event field - not a clean one.
  if [ -z "${text//[[:space:]]/}" ]; then
    echo "the $label is empty - nothing was scanned" >&2
    return 2
  fi
  printf '%s\n' "$text" | match "$label" "$allow"
  rc=${PIPESTATUS[1]}
  [ $rc -eq 2 ] && return 2
  echo "scanned the $label, $(printf '%s\n' "$text" | wc -l | tr -d ' ') lines" >&2
  # match answers "found", so its 0 is this scan's 1.
  [ $rc -eq 1 ] && return 0
  return 1
}

# planted_png [TYPE DATA]...: a PNG's bytes on stdout - signature, IHDR, each
# chunk given (DATA in printf's escapes), IEND. The CRCs are left at zero: the
# scan never checks them.
png_chunk() {
  local data len
  data=$(mktemp) || return 2
  printf "$2" > "$data"
  len=$(wc -c < "$data")
  local size
  size=$(printf '\\%03o\\%03o\\%03o\\%03o' $((len >> 24 & 255)) $((len >> 16 & 255)) $((len >> 8 & 255)) $((len & 255)))
  printf "$size"
  printf '%s' "$1"
  cat "$data"
  printf '\0\0\0\0'
  rm -f "$data"
}
planted_png() {
  printf '\211PNG\r\n\032\n'
  png_chunk IHDR '\0\0\0\1\0\0\0\1\010\0\0\0\0'
  while [ $# -ge 2 ]; do png_chunk "$1" "$2"; shift 2; done
  png_chunk IEND ''
}

# none_caught STRICT WHAT LINE...: every line passes the scan under STRICT, or
# each one refused is named, so a failure says which ordinary line it was.
none_caught() {
  local st=$1 what=$2 l rc
  shift 2
  [ $# -gt 0 ] || { echo "self-test: none_caught was given no $what to check" >&2; return 2; }
  printf '%s\n' "$@" | strict=$st match planted > /dev/null
  rc=$?
  [ $rc -eq 1 ] && return 0
  # 0 is a line caught; anything else is the scan failing, which says nothing
  # about the lines and is said as such.
  [ $rc -eq 0 ] || { echo "self-test: the scan failed ($rc) on the ${what}s" >&2; return 2; }
  for l in "$@"; do
    printf '%s\n' "$l" | strict=$st match planted > /dev/null
    [ $? -eq 1 ] || echo "self-test: $what '$l' was caught" >&2
  done
  return 2
}

self_test() {
  local tmp rc n=0 w s planted
  local docs="${docs_repo}"
  # Every refused name, in every spelling of its separator and once in
  # capitals - all built at run time.
  for w in $words; do
    for s in - _ ' ' ''; do
      planted="${w//:/$s}"
      printf 'see %s for why\n' "$planted" | match planted > /dev/null
      [ $? -eq 0 ] || { echo "self-test: '$planted' was not caught" >&2; return 2; }
      n=$((n + 1))
    done
    planted="${w//:/-}"
    printf 'see %s for why\n' "${planted^^}" | match planted > /dev/null
    [ $? -eq 0 ] || { echo "self-test: '${planted^^}' was not caught" >&2; return 2; }
    n=$((n + 1))
  done
  # The assistant's working directory shares a prefix with a refused name and
  # is not one.
  for planted in "claude""-workspace" "claude"" workspace"; do
    printf 'in the %s directory\n' "$planted" | match planted > /dev/null 2>&1
    [ $? -eq 1 ] || { echo "self-test: '$planted' was caught" >&2; return 2; }
    n=$((n + 1))
  done
  # And a list of its own, spelt apart from $words, so that a name dropped from
  # that list fails here rather than silently stops being asked about.
  local required=("kubetower""-docs" "claude""-work" "claude""-plugins" "Claude""-global"
    "Claude""-Kubetower" "Kube""Deck" "kube"" deck" "KUBE""DECK"
    "kubetower"" docs" "kubetower""_docs" "kubetower""docs")
  for planted in "${required[@]}"; do
    printf 'moved to %s\n' "$planted" | match planted > /dev/null
    [ $? -eq 0 ] || { echo "self-test: '$planted' was not caught" >&2; return 2; }
    n=$((n + 1))
  done
  # One of each identifier, in capitals and in lower case.
  for id in D O FX d o fx; do
    printf 'decided in %s-%d\n' "$id" 35 | match planted > /dev/null
    [ $? -eq 0 ] || { echo "self-test: an $id identifier was not caught" >&2; return 2; }
    n=$((n + 1))
  done
  # A recommendation and a review comment, in capitals.
  for planted in "R-$((3 + 4))" "C$((10 + 2)).3" "(#$((170 + 8)), C$((10 + 6)))" \
      "(#$((170 + 8)),C$((10 + 6)))" "(#$((170 + 8)), C$((10 + 6)), C$((10 + 7)))" \
      "(#$((170 + 8)); C$((10 + 6)))" "#$((170 + 8)) C$((10 + 6))" "as noted in C$((10 + 2)).3." \
      "C$((10 + 2)).3 of the review" "R-$((10 + 2))" "C$((10 + 2)).$((30 + 4))" "x_R-$((10 + 2))"; do
    printf 'as said in %s\n' "$planted" | match planted > /dev/null
    [ $? -eq 0 ] || { echo "self-test: '$planted' was not caught" >&2; return 2; }
    n=$((n + 1))
  done
  # The review pattern's leading anchor at the start of a line, where nothing
  # comes before the recommendation; and an underscore before it, which the
  # anchor takes as a separator: one glued to a name by `_` still cites one.
  for planted in "R-$((10 + 2)) applies" "R-$((3 + 4)): done"; do
    printf '%s\n' "$planted" | match planted > /dev/null
    [ $? -eq 0 ] || { echo "self-test: '$planted' at the start of a line was not caught" >&2; return 2; }
    n=$((n + 1))
  done
  # The working rules by number, and who did the work. Each shape of
  # `rule_alts` and `doer_alts`, and each word of a shape, is planted on its
  # own: every plant is caught, and by exactly one entry, so removing any
  # alternative leaves at least one plant uncaught. The plants are written out
  # here rather than built from the patterns, which would follow a removal.
  local R=R p
  local rule_plants=("(${R}1)" "${R}5 §5" "${R}5§5" "${R}6: the merge" "${R}4's gate" "${R}4’s gate"
    "${R}1, ${R}2" "${R}1 and ${R}2" "${R}1 or ${R}2" "${R}1 to ${R}6" "${R}1/${R}2" "${R}1-${R}6"
    "${R}1–${R}6" "${R}1—${R}6" "${R}1 - attribution" "${R}1 – attribution" "${R}1 — attribution"
    "rule ${R}6" "Rule ${R}6" "rules ${R}1 and more" "per rule ${R}6")
  for p in as under per see by violates breaks breaking "according to" cf.; do
    rule_plants+=("$p ${R}6")
  done
  for p in forbids requires says asks states allows permits prohibits mandates demands wants binds \
           governs applies; do
    rule_plants+=("${R}1 $p it")
  done
  for p in "holds" "hold" "held" "stands" "covers" "still holds" "now holds" "no longer holds" \
           "does not hold" "did not hold" "not held" "Holds" "HOLDS" "Still holds" "Does Not hold"; do
    rule_plants+=("${R}4 $p." "\`${R}4\` $p." "**${R}4** $p.")
  done
  rule_plants+=("${R}4 holds here" "${R}4 holds for it" "${R}4 stands, then" "(see: ${R}4 holds)"
    "${R}4  holds." "${R}4	holds.")
  for p in "is met" "is not met" "is still met" "are met" "was satisfied" "were respected" \
           "stays followed" "remains kept" "was broken" "is violated" "is enforced" \
           "was not followed" "is no longer met" "IS MET" "Is Met"; do
    rule_plants+=("${R}4 $p" "\`${R}4\` $p" "**${R}4** $p")
  done
  for p in "isn't met" "isn’t met" "wasn't followed" "aren’t respected" "weren't kept" \
           "has been met" "have been followed" "had been broken" "hasn't been met" \
           "is not yet met" "is still not met" "is fully met" "has always been respected" \
           "doesn't hold." "didn’t hold." "does not yet hold." "never held." \
           "ISN'T MET" "ISN’T MET" "has held." "hasn’t held." "isn't really met" "is not quite met" \
           "is not being followed" "doesn't really hold."; do
    rule_plants+=("${R}4 $p")
  done
  rule_plants+=("${R}4." "Checked ${R}4." "\`${R}4\`.")
  for p in attribution commits sessions issues "work items" "done" branches; do
    rule_plants+=("${R}1 ($p)" "${R}1 (${p^})")
  done
  local doer_plants=("Dana's agent took it" "Dana’s agent took it" "taken by Dana's session"
    "Taken by dana-1’s sessions" "labelled by-agent"
    "written by AI agents" "a coding agent wrote it" "Agents opened it." "Done. Agents opened it."
    "- Agents opened it")
  for p in an a the my our this that each one another; do
    doer_plants+=("$p agent took it")
  done
  for p in written authored made generated produced opened created assisted; do
    doer_plants+=("agent-$p" "agents-$p")
  done
  local alt hits
  for planted in "${rule_plants[@]}"; do
    printf '%s\n' "$planted" | strict='rules' match planted > /dev/null
    [ $? -eq 0 ] || { echo "self-test: '$planted' was not caught in a message" >&2; return 2; }
    hits=0
    for alt in "${rule_alts[@]}"; do
      printf '%s\n' "$planted" | grep -qE -e "$alt" && hits=$((hits + 1))
    done
    [ $hits -eq 1 ] || { echo "self-test: '$planted' is caught by $hits citation shapes, not one" >&2; return 2; }
    n=$((n + 1))
  done
  for planted in "${doer_plants[@]}"; do
    printf '%s\n' "$planted" | strict='rules doer' match planted > /dev/null
    [ $? -eq 0 ] || { echo "self-test: '$planted' was not caught in a comment" >&2; return 2; }
    printf '%s\n' "$planted" | strict='rules' match planted > /dev/null
    [ $? -eq 1 ] || { echo "self-test: '$planted' was caught in a message" >&2; return 2; }
    hits=0
    for alt in "${doer_alts[@]}"; do
      printf '%s\n' "$planted" | grep -qiE -e "$alt" && hits=$((hits + 1))
    done
    [ $hits -eq 1 ] || { echo "self-test: '$planted' is caught by $hits author shapes, not one" >&2; return 2; }
    n=$((n + 1))
  done
  # A word character glued before the R holds each shape's leading anchor.
  none_caught rules 'the bare R-number' 'R7 and R10 and lower r1' 'a Cloudflare R2 bucket' \
    'Issuer: "CN=R3"' 'an AWS R5 instance' 'the R2 resistor' 'stored in R2, then R3 signs it' \
    'R2 holds the objects' 'R3 held the intermediate key' 'R3 is clean' 'R2.5 is out' \
    'served from R2.dev' 'foo_R2: the bucket' "AR2's tail" || return 2
  # Each citation shape's word boundaries: the same shapes with a word
  # character glued before the R (or before the shape's word), and after the
  # possessive's s, are ordinary text.
  none_caught rules 'a glued citation shape' 'xR5 §5' 'xR5§5' 'xR1, R2' 'xR1/R2' 'xR1 - attribution' \
    'alias R6' 'subrules R6' 'xR1 forbids it' 'xR4 holds.' 'xR4 is met' 'xR4.' 'xR1 (Done)' \
    "the R4'sx tag" "the R4’sx tag" || return 2
  none_caught 'rules doer' 'the ordinary agent' 'the User-Agent header' 'the Datadog agent' \
    'an agent-based collector' 'monitoring agents' 'restart the agent on node-a' \
    'Restarted the agents.' 'reinstall each agent' 'stop that agent' \
    'Looks good: monitoring agents report in.' "botocore's session variable list" \
    "closing it kills every process group of the PTY's session" "a link to the window's session" || return 2
  # Who approved, where the captures are, and a private network's host: each
  # shape, with each maintainer and each word, in every mode. The maintainers'
  # names come from a list of the self-test's own, cut in other places than
  # `people`, so a name truncated or replaced there fails here instead of
  # being planted from the same mistake.
  local own_people=('Th''omas' 'Ni''colas') person_plants=() share_plants=() lan_plants=() name
  local listed=() k
  for name in $people; do listed+=("${name//:/}"); done
  [ "${listed[*]}" = "${own_people[*]}" ] \
    || { echo "self-test: people lists ${listed[*]}, not the self-test's ${own_people[*]}" >&2; return 2; }
  for name in "${own_people[@]}"; do
    for p in approved validated okayed "signed off" decided asked requested agreed accepted \
             confirmed chosen taken answered merged; do
      person_plants+=("$p by $name" "$p  by $name" "${p^} by ${name,,}")
    done
    for p in session sessions agent agents call decision approval go ok okay word answer request \
             review capture captures machine server drive share PR PRs "pull request" "pull requests"; do
      person_plants+=("$name's $p" "$name’s $p")
    done
    for p in approved decided validated asked agreed okayed "signed off" chose wants answered merged; do
      person_plants+=("$name $p it")
    done
    person_plants+=("per $name" "Per ${name,,}," "(per $name)")
  done
  for p in capture captures screenshot screenshots "screen recording" binary \
           binaries installer installers apk aab executable exe; do
    share_plants+=("the $p is on the NAS" "copied the $p to the nas")
  done
  for p in on to onto in into from under; do share_plants+=("the captures $p the NAS"); done
  # Words between the noun and the storage, 40 to 55 characters of them: the
  # window is 60, and a narrower one lets a capture or a package through.
  share_plants+=("the captures from yesterday's run of the release job are on the"" NAS"
    "the apk for the alpha track, signed and zipped, is on the"" NAS")
  for p in folder folders path directory; do share_plants+=("the NAS $p" "the nas ${p^^}"); done
  p="the captures are on the"" nas"; share_plants+=("${p^^}")
  # UNC paths, built from a backslash so this file spells none, refused in
  # prose and passed in the tree.
  local bs='\' unc_plants=()
  unc_plants=("kept in $bs$bs""files01$bs""share" "see $bs$bs""fileserver$bs""captures\$$bs""2026"
    "($bs$bs""192.0.2.9$bs""depot)" "at $bs$bs""nas.local$bs""captures"
    "see $bs$bs$bs$bs""files01$bs$bs""depot" "the long form $bs$bs?$bs""UNC$bs""files01$bs""depot"
    "see:$bs$bs""files01$bs""depot" "Path:$bs$bs""files01$bs""depot" "(1:$bs$bs""files01$bs""depot)" "from C:$bs$bs""kt$bs$bs""x then $bs$bs""files01$bs""depot"
    "C:$bs$bs""kt$bs$bs""x see:$bs$bs""files01$bs""depot"
    "the long form $bs$bs.$bs""UNC$bs""files01$bs""depot" "\`$bs$bs""files01$bs""depot\`")
  for planted in "${unc_plants[@]}"; do
    for strict in 'rules prose' 'rules doer prose'; do
      printf '%s\n' "$planted" | match planted > /dev/null
      [ $? -eq 0 ] || { echo "self-test: '$planted' was not caught ($strict)" >&2; return 2; }
    done
    printf '%s\n' "$planted" | strict='rules' match planted > /dev/null
    [ $? -eq 1 ] || { echo "self-test: '$planted' was caught in the tree" >&2; return 2; }
    n=$((n + 1))
  done
  strict=''
  printf 'see %s\n' "$bs$bs""files01$bs""share" | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: a UNC path passed a comment" >&2; return 2; }
  none_caught 'rules doer prose' 'a placeholder UNC path' "On UNC paths, \`$bs$bs""server$bs""share$bs\` is the path statted." \
    "$bs$bs""host$bs""share" "$bs$bs""srv$bs""win$bs""explorer.exe" "$bs$bs""files.example$bs""docs" || return 2
  # Hosts on a 192.168 network, none of them a real one, and the same written
  # with dashes as a node name spells it.
  lan_plants=("192.168.$((60 + 5)).3" "192.168.$((70 + 7)).$((20 + 7))" "http://192.168.$((40 + 2)).$((0 + 1)):8787"
    "192.168.$((50 + 3)).$((200 + 54))" "192.168.0.$((0 + 1))0" "ip-192-168-$((70 + 7))-$((20 + 7)).ec2.internal"
    "node-192-168-$((40 + 2))-9")
  for planted in "${person_plants[@]}" "${share_plants[@]}" "${lan_plants[@]}"; do
    for strict in '' 'rules' 'rules doer'; do
      printf 'kept %s here\n' "$planted" | match planted > /dev/null
      [ $? -eq 0 ] || { echo "self-test: '$planted' was not caught (${strict:-tree})" >&2; return 2; }
    done
    n=$((n + 1))
  done
  # A name and its verb on two lines, or with blank lines between, in every mode.
  for name in "${own_people[@]}"; do
    for planted in "approved by"$'\n'"$name" "per"$'\n'"$name" "$name"$'\n'"merged it" \
                   "approved by"$'\n\n'"$name" "per"$'\n \n\n'"$name" "$name"$'\r\n\r\n'"merged it"; do
      for strict in '' 'rules' 'rules doer'; do
        printf '%s\n' "$planted" | match planted > /dev/null
        [ $? -eq 0 ] || { echo "self-test: '${planted//$'\n'/ / }' over two lines was not caught (${strict:-tree})" >&2; return 2; }
      done
      n=$((n + 1))
    done
  done
  strict=''
  for name in "${own_people[@]}"; do k=${name,,}
    none_caught 'rules doer' 'a name glued to a hyphen' "the dana-$k slug" "dana-$k's session" \
      "the ${k}_bot account" "$k-ops approved it" "approved by $k-ops" || return 2
  done
  none_caught 'rules doer prose' 'an ordinary person, share or network' 'a 500 MiB claim on a 40 TiB NAS' \
    'the NAS export' 'statfs() returned the share' "192.168.0.0/16" "except 192.168.$((60 + 5)).0/24" \
    '192.0.2.27' 'owned by @thonicdev' 'approved by the reviewer' "Dana's call" 'a sharedrive' \
    '10.192.168.1' 'a NAS mounted as a PersistentVolume' 'the backup is copied onto the NAS nightly' \
    'files on the NAS over NFS' 'Google Shared Drives are not supported' 'mount the NAS drive in the pod' \
    'on the shared drive' 'the NAS share holds the volumes' 'a path like C:\Users\dana' \
    'the regex \\d+' 'starting C:\\kt\\kubetower.exe' 'D:\\x\\y' 'at C:\\\\Users\\\\x' \
    '"C:\\Users\\x\\AppData\\f.yaml"' 'C:\\Program Files\\KubeTower\\kubetower.exe' \
    '"D:\\a\\b\\c\\f2"' 'C:\\Program Files (x86)\\KubeTower\\bin\\kt.exe' '${HOME}\\kt\\x\\y' 'see C:\\kt\\a\\b, then D:\\x\\y\\z.' '"C:\\\\Users\\\\x\\\\AppData\\\\f.yaml"' 'see c:\\kt\\build 2\\out\\x64' \
    'HKLM\\SOFTWARE\\Microsoft\\Windows' '"HKCU\\Software\\Classes\\kubetower"' \
    '"line1\\nline2\\nline3"' '%APPDATA%\\kubetower\\config.yaml' '.\\scripts\\build\\win.ps1' \
    '\\.\pipe\docker_engine' '\\.\PhysicalDrive0' 'ip-10-0-1-27.ec2.internal' 'node-192-168-0-0' \
    "opened by tmux's session" "held by root's session" "closed by ssh’s session" "kept by screen's sessions" \
    'In this setup, volumes live on the NAS' 'the build cache is kept on the NAS' \
    'builds pull images from a registry on the NAS' 'session recordings are stored on a volume of the NAS' 'the recordings are on the NAS' \
    'it is on the NAS' 'the logs go to the NAS' \
    'see \\\\server\\share' 'the long form \\?\UNC\server\share' || return 2
  # A pattern given through PUBLIC_CHECK_EXTRA is applied as it is, so the
  # network under its prefix is refused although the 192.168 allow-list
  # passes any .0. Planted with a documentation prefix: the real ones are
  # only ever in the secret.
  local planted_extra='\b198\.51\.100\.' extra_line
  for extra_line in '198.51.100.0/24' 'the 198.51.100.0/24 network' 'host 198.51.100.27'; do
    for mode in message comment; do
      printf 'feat: x\n\n%s\n' "$extra_line" | PUBLIC_CHECK_EXTRA=$planted_extra bash "$self" $mode "planted extra" > /dev/null 2>&1
      [ $? -eq 1 ] || { echo "self-test: '$extra_line' passed a $mode through PUBLIC_CHECK_EXTRA" >&2; return 2; }
      printf 'feat: x\n\n%s\n' "$extra_line" | PUBLIC_CHECK_EXTRA= bash "$self" $mode "planted extra" > /dev/null 2>&1
      [ $? -eq 0 ] || { echo "self-test: '$extra_line' failed a $mode with no PUBLIC_CHECK_EXTRA" >&2; return 2; }
    done
    n=$((n + 1))
  done
  printf 'feat: x\n\n192.168.0.0/16\n' | PUBLIC_CHECK_EXTRA=$planted_extra bash "$self" message "planted extra" > /dev/null 2>&1
  [ $? -eq 0 ] || { echo "self-test: 192.168.0.0/16 failed a message under PUBLIC_CHECK_EXTRA" >&2; return 2; }
  local who1=${people%% *}; who1=${who1//:/}
  printf 'feat: x\n\napproved by %s\n' "$who1" | bash "$self" message "planted description" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: an approval by name passed a message" >&2; return 2; }
  # The lines a branch adds are read as the tree reads them: a closing line
  # naming the private repository fails them, as it fails the tree.
  local closes="Closes thonicdev/kubetower-""docs#12"
  printf '%s\n' "$closes" | bash "$self" lines "planted lines" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: a closing line naming the private repository passed lines" >&2; return 2; }
  printf 'host 192.168.%d.%d\n' 77 27 | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: a private network's host passed a comment" >&2; return 2; }
  # And each mode carries the patterns it should, end to end: a rule number
  # fails a message, a commit and a comment (the tree: below); the agent fails
  # a comment and passes a message.
  local cite="as R$((3 + 3)) says"
  printf 'feat: x\n\n%s\n' "$cite" | bash "$self" message "planted description" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: a rule number passed a message" >&2; return 2; }
  printf '%s\n' "$cite" | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: a rule number passed a comment" >&2; return 2; }
  printf 'taken by the %s\n' "agent" | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: the agent passed a comment" >&2; return 2; }
  printf 'feat: x\n\ntaken by the %s\n' "agent" | bash "$self" message "planted description" > /dev/null 2>&1
  [ $? -eq 0 ] || { echo "self-test: the agent failed a message" >&2; return 2; }
  # A comment gets no Closes allowance, and an empty one is not clean.
  printf 'Closes thonicdev/%s#58\n' "$docs" | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 1 ] || { echo "self-test: a Closes line passed a comment" >&2; return 2; }
  printf 'Looks good: the test covers both paths.\n' | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 0 ] || { echo "self-test: an ordinary comment was refused" >&2; return 2; }
  printf 'Restart the agent on node-a after the upgrade.\n' | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 0 ] || { echo "self-test: a monitoring agent's restart was refused in a comment" >&2; return 2; }
  printf '' | bash "$self" comment "planted comment" > /dev/null 2>&1
  [ $? -eq 2 ] || { echo "self-test: an empty comment read as clean" >&2; return 2; }
  n=$((n + 1))

  # And the things that look close and are ordinary.
  local ordinary=('sha-256' 'ISO-8601' 'a D-day' 'kubetower-helm-charts#2' 'FX rates'
    'an R-squared fit' 'r-2 lower case' 'c1.2 lower case' 'a C-level line' '1 - 5/R'
    'C1 controls' '(#178)' 'M 1 1 C1.5 2 3 4' 'node-R-2' 'Issuer: CN=R3' 'BR-24 cable'
    'node-R2' 'an R23 line' 'gas #4 C2H6 sample'
    # Each anchor of the review pattern holds one of these: a letter glued
    # before the C, a letter after the recommendation's number.
    'the SC12.3 part' 'the R-7a form'
    'covid-19' 'x-1' 'demo-1' 'utf-8' 'the KubeTower console' 'Closes #5'
    'the kubetower-extra contract' 'docs/SERVER-MODE-THREAT-MODEL.md')
  none_caught '' 'the ordinary line' "${ordinary[@]}" || return 2

  # The Closes allowance: a line that only closes a documentation issue passes
  # a message, and nothing else rides on it.
  printf 'feat: a change\n\nCloses thonicdev/%s#58\r\ncloses %s#59\n' "$docs" "$docs" \
    | bash "$self" message "planted description" 2> /dev/null > /dev/null
  [ $? -eq 0 ] || { echo "self-test: a Closes line was refused" >&2; return 2; }
  for planted in "see $docs#58" "Closes $docs#58 as decided in D-$((30 + 5))" \
                 "Closes $docs#58, and $docs has the rest" "Fixes $docs#58"; do
    printf 'feat: a change\n\n%s\n' "$planted" | bash "$self" message "planted description" > /dev/null 2>&1
    [ $? -eq 1 ] || { echo "self-test: '$planted' passed a message" >&2; return 2; }
    n=$((n + 1))
  done
  printf '' | bash "$self" message "planted description" > /dev/null 2>&1
  [ $? -eq 2 ] || { echo "self-test: an empty message read as clean" >&2; return 2; }

  # Then the scans end to end, in a throwaway repository.
  tmp=$(mktemp -d) || return 2
  (
    set -e
    cd "$tmp"
    git init -q
    git config user.name self-test
    git config user.email self-test@example.invalid
    git config core.autocrlf false
    printf 'clean\n' > a.txt
    git add a.txt
    git commit -q -m 'chore: a clean start'
    git commit -q --allow-empty -m 'chore: a clean message'
  ) || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" tree ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 0 ] || { echo "self-test: a clean tree was refused ($rc)" >&2; rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" commits HEAD~1..HEAD ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 0 ] || { echo "self-test: a clean message was refused ($rc)" >&2; rm -rf "$tmp"; return 2; }
  # A squash of a pull request closing a documentation issue lands on main.
  ( cd "$tmp" && git commit -q --allow-empty -m "feat: a change" -m "Closes thonicdev/$docs#58" ) \
    || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" commits HEAD~1..HEAD ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 0 ] || { echo "self-test: a squash closing an issue was refused ($rc)" >&2; rm -rf "$tmp"; return 2; }
  ( cd "$tmp" \
    && git commit -q --allow-empty -m "feat: a change" -m "as decided in d-$((30 + 5))" ) \
    || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" commits HEAD~3..HEAD ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 1 ] || { echo "self-test: a planted commit message passed ($rc)" >&2; rm -rf "$tmp"; return 2; }
  # A rule number cited in a commit message fails the commits scan.
  ( cd "$tmp" && git commit -q --allow-empty -m "fix: a change" -m "as R$((3 + 3)) says" ) \
    || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" commits HEAD~1..HEAD ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 1 ] || { echo "self-test: a rule number passed a commit message ($rc)" >&2; rm -rf "$tmp"; return 2; }
  # A file named after a private repository, with nothing wrong inside it.
  ( cd "$tmp" && printf 'clean\n' > "${docs}-notes.md" && git add "${docs}-notes.md" ) \
    || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" tree ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 1 ] || { echo "self-test: a planted file name passed ($rc)" >&2; rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && git rm -q --cached "${docs}-notes.md" && rm "${docs}-notes.md" ) \
    || { rm -rf "$tmp"; return 2; }
  # And a Closes line in a file, which gets no allowance.
  ( cd "$tmp" && printf 'Closes %s#58\n' "$docs" > b.txt && git add b.txt ) || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" tree ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 1 ] || { echo "self-test: a planted file passed ($rc)" >&2; rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && git rm -q --cached b.txt && rm b.txt ) || { rm -rf "$tmp"; return 2; }
  # The tree refuses a rule number cited anywhere - a code comment, a step of
  # a workflow, a YAML file outside the workflows - except in the value of a
  # CI job's `name:` key, at a job's four spaces, in a workflow's YAML.
  local job="    name: ${R}1 - attribution" lines
  local passes=(".github/workflows/g.yml:jobs:~  guard:~$job~    runs-on: x"
    ".github/workflows/g.yaml:jobs:~  guard:~$job # the attribution guard")
  local refused=(".github/workflows/g.yml:      - run: echo '${R}1 - attribution'"
    ".github/workflows/g.yml:jobs:~  guard:~    steps:~      - uses: x~        name: ${R}1 - attribution"
    ".github/workflows/g.yml:jobs:~  guard:~    steps:~      - uses: x~        with:~          name: ${R}1 - attribution"
    ".github/workflows/g.yml:jobs:~  guard:~    steps:~      - run: |-~          name: ${R}1 - attribution"
    ".github/workflows/README.md:$job"
    ".github/workflows/g.yml:jobs:~  guard:~    name: guard # as ${R}6 says"
    ".github/workflows/g.yml:jobs:~  guard:~    name: guard${tab}# as ${R}6 says"
    ".github/workflows/sub/g.yml:jobs:~  guard:~$job"
    "ci/g.yml:$job" "main.go:// as ${R}6 says, the branch is reviewed")
  for planted in "${passes[@]/#/0:}" "${refused[@]/#/1:}"; do
    # want:file:lines, the lines joined by `~`.
    lines=${planted#*:}; lines=${lines#*:}
    local want=${planted%%:*} file=${planted#*:}; file=${file%%:*}
    ( cd "$tmp" && mkdir -p "$(dirname "$file")" && printf '%s\n' "${lines//\~/$'\n'}" > "$file" \
      && git add "$file" ) || { rm -rf "$tmp"; return 2; }
    ( cd "$tmp" && bash "$self" tree ) > /dev/null 2>&1
    rc=$?
    [ $rc -eq "$want" ] || { echo "self-test: '$lines' in $file answered $rc, not $want" >&2; rm -rf "$tmp"; return 2; }
    ( cd "$tmp" && git rm -q -f "$file" ) || { rm -rf "$tmp"; return 2; }
    n=$((n + 1))
  done
  # Labels, through a stand-in for gh that lists the planted ones: a clean
  # list passes, a description or a name citing a rule or a private name
  # fails, and a repository with no labels is a read that saw nothing. With
  # PLANTED_GH_FAIL=label or repo, that list prints a clean answer and then
  # fails, as gh does midway: a failed list is no scan.
  # shellcheck disable=SC2016 # the stand-in's own variables, expanded when it runs
  if ! { mkdir "$tmp/bin" \
    && printf '%s\n' '#!/usr/bin/env bash' 'case "$1 $2" in' \
      '  "label list") [ "${PLANTED_GH_FAIL:-}" = label ] && { printf "bug\tclean\n"; exit 1; }; cat "$PLANTED_LABELS" ;;' \
      '  "repo view") echo example ;;' \
      '  "repo list") echo example/planted; [ "${PLANTED_GH_FAIL:-}" = repo ] && exit 1; exit 0 ;;' \
      '  *) exit 1 ;;' 'esac' > "$tmp/bin/gh" \
    && chmod +x "$tmp/bin/gh"; }; then
    rm -rf "$tmp"; return 2
  fi
  local tab=$'\t' labels_rc
  for planted in "0:bug${tab}Something is not working" "1:validated${tab}Qualified as ${R}4 says" \
                 "1:hold${tab}Not merged; see $docs" "1:${R}6's gate${tab}" "2:"; do
    printf '%s\n' "${planted#*:}" | sed '/^$/d' > "$tmp/labels"
    PATH="$tmp/bin:$PATH" PLANTED_LABELS="$tmp/labels" bash "$self" labels example/planted > /dev/null 2>&1
    labels_rc=$?
    [ $labels_rc -eq "${planted%%:*}" ] \
      || { echo "self-test: labels '${planted#*:}' answered $labels_rc" >&2; rm -rf "$tmp"; return 2; }
    n=$((n + 1))
  done
  printf 'bug\tclean\n' > "$tmp/labels"
  for planted in "label:example/planted" "repo:"; do
    # shellcheck disable=SC2086 # empty: the public repositories are listed
    PATH="$tmp/bin:$PATH" PLANTED_LABELS="$tmp/labels" bash "$self" labels ${planted#*:} > /dev/null 2>&1
    labels_rc=$?
    [ $labels_rc -eq 0 ] || { echo "self-test: clean labels ($planted) answered $labels_rc" >&2; rm -rf "$tmp"; return 2; }
    # shellcheck disable=SC2086 # empty: the public repositories are listed
    PATH="$tmp/bin:$PATH" PLANTED_LABELS="$tmp/labels" PLANTED_GH_FAIL="${planted%%:*}" \
      bash "$self" labels ${planted#*:} > /dev/null 2>&1
    labels_rc=$?
    [ $labels_rc -eq 2 ] || { echo "self-test: a failing gh ${planted%%:*} list answered $labels_rc" >&2; rm -rf "$tmp"; return 2; }
    n=$((n + 1))
  done
  # A binary file is read by its words, not its bytes: an identifier the
  # compressed data of a PNG spells by chance passes, the same identifier in a
  # text file fails, and a PNG saying a private name in a text chunk fails, as
  # does one carrying text the scan cannot read.
  local by_chance="x\0\1d-$((30 + 5))\0\2y"
  ( cd "$tmp" && planted_png IDAT "$by_chance" > shot.png && git add shot.png ) || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" tree ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 0 ] || { echo "self-test: a PNG whose bytes spell an identifier was refused ($rc)" >&2; rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && printf "$by_chance" | tr '\000\001\002' '   ' > c.txt && git add c.txt ) || { rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && bash "$self" tree ) > /dev/null 2>&1
  rc=$?
  [ $rc -eq 1 ] || { echo "self-test: the same identifier in a text file passed ($rc)" >&2; rm -rf "$tmp"; return 2; }
  ( cd "$tmp" && git rm -q --cached c.txt && rm c.txt ) || { rm -rf "$tmp"; return 2; }
  local chunk
  for chunk in "tEXt:Comment\0see $docs" "iTXt:Comment\0\0\0en\0\0see $docs" "zTXt:Comment\0\0xyz"; do
    ( cd "$tmp" && planted_png IDAT "$by_chance" "${chunk%%:*}" "${chunk#*:}" > shot.png && git add shot.png ) \
      || { rm -rf "$tmp"; return 2; }
    ( cd "$tmp" && bash "$self" tree ) > /dev/null 2>&1
    rc=$?
    [ $rc -eq 1 ] || { echo "self-test: a PNG with a planted ${chunk%%:*} chunk passed ($rc)" >&2; rm -rf "$tmp"; return 2; }
    n=$((n + 1))
  done
  rm -rf "$tmp"
  echo "ok    self-test - $n planted references caught, each citation and author shape"
  echo "      on its own, ${#ordinary[@]} ordinary lines and two Closes lines passed, and a"
  echo "      planted commit message, file name, file, rule citation, label and PNG text"
  echo "      chunk each failed a real scan while a squash closing an issue, a CI job"
  echo "      named after its rule and an identifier spelt by a PNG's bytes did not"
}

case "${1:-}" in
  --self-test)
    # A multibyte character inside a bracket expression reads differently under
    # the C locale: every plant runs under UTF-8, then again under C, so a
    # pattern that holds in one locale only fails here. Both locales are set
    # here, whatever the caller's: a caller's LC_ALL=C would otherwise make
    # both passes C.
    if [ "${PUBLIC_CHECK_SELF_TEST_C:-}" = 1 ] && [ "${LC_ALL:-}" = C ]; then
      self_test || exit $?
      echo "ok    self-test - the LC_ALL=C pass alone, as the second pass of a run"
      exit 0
    fi
    [ -z "${PUBLIC_CHECK_SELF_TEST_C:-}" ] || echo "note  self-test - PUBLIC_CHECK_SELF_TEST_C was set by the caller; ignored, both passes run" >&2
    unset PUBLIC_CHECK_SELF_TEST_C
    # A UTF-8 locale reads é as one character; one that is missing falls back
    # to C without a word, and the first pass would then be the second's twin.
    [ "$(printf '\303\251' | LC_ALL=C.UTF-8 grep -c '^.$')" = 1 ] \
      || { echo "self-test: no C.UTF-8 locale here, so the UTF-8 pass cannot run" >&2; exit 2; }
    LC_ALL=C.UTF-8
    export LC_ALL
    self_test || exit $?
    echo "ok    self-test - under LC_ALL=C.UTF-8"
    out=$(PUBLIC_CHECK_SELF_TEST_C=1 LC_ALL=C bash "$self" --self-test 2>&1)
    rc=$?
    [ $rc -eq 0 ] || { printf '%s\n' "$out" | sed 's/^/LC_ALL=C: /' >&2
      echo "self-test: failed under LC_ALL=C ($rc)" >&2; exit 2; }
    echo "ok    self-test - the same again under LC_ALL=C"
    exit 0 ;;
  tree) strict='rules'; tree; rc=$? ;;
  labels) shift; strict='rules prose'; labels "$@"; rc=$? ;;
  # Read as a comment is before it is posted.
  comments) shift; strict='rules doer prose'; comments "$@"; rc=$? ;;
  commits)
    [ -n "${2:-}" ] || { echo "usage: $0 commits <range>" >&2; exit 2; }
    strict='rules prose'
    commits "$2"; rc=$? ;;
  # Lines a branch adds to files, read as the tree is: no prose shapes.
  # Close to the tree, not the same: no closing line is blanked, as the tree
  # blanks none, but a workflow job's name and the file names are not known
  # here.
  lines)
    [ -n "${2:-}" ] || { echo "usage: $0 lines <label> < text" >&2; exit 2; }
    strict='rules'
    message "$2" none; rc=$? ;;
  message)
    [ -n "${2:-}" ] || { echo "usage: $0 message <label> < text" >&2; exit 2; }
    strict='rules prose'
    message "$2"; rc=$? ;;
  comment)
    # A comment gets no Closes allowance: closing is the pull request's.
    [ -n "${2:-}" ] || { echo "usage: $0 comment <label> < text" >&2; exit 2; }
    strict='rules doer prose'
    message "$2" none; rc=$? ;;
  *) echo "usage: $0 tree | commits <range> | message <label> | lines <label> | comment <label> | labels [owner/repo]... | comments [owner/repo]... | --self-test" >&2; exit 2 ;;
esac

case $rc in
  0) echo "no private references" ;;
  1) echo "::error::a private reference would be published - state the reasoning in plain words instead" ;;
  *) echo "::error::the scan could not run, so it saw nothing" ;;
esac
exit $rc
