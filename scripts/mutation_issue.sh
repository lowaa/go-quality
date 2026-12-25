#!/usr/bin/env bash
# Keeps one GitHub issue in step with a repo's weekly mutation run, so a
# failing run is seen: GitHub mails a scheduled run's failure only to whoever
# last edited the cron line. reusable-mutation.yml runs it, from its own
# commit, when the caller sets report-issue.
#
#   RUN_URL=<the run's page> GH_REPO=<owner/repo> mutation_issue.sh RESULT
#
# RESULT is the mutation job's:
#   failure    open the issue, or comment on it when it is already open
#   cancelled  the same: the workflow skips this script when a person cancels
#              the run, so this is a job that hit its time limit
#   success    close the issue, if it is open
#
# gh reads GH_REPO, and GH_TOKEN, which needs issues: write.
set -euo pipefail

title="The weekly mutation run is failing"

usage() {
  echo "usage: RUN_URL=<run page> GH_REPO=<owner/repo> mutation_issue.sh success|failure|cancelled" >&2
  exit 2
}
(($# == 1)) && [[ -n "${RUN_URL:-}" && -n "${GH_REPO:-}" ]] || usage
case "$1" in
  success) ;;
  failure) what="failed" ;;
  cancelled) what="was stopped before it finished, probably by the job's time limit" ;;
  *) usage ;;
esac

# Listed, not searched: the search index lags, and matches titles loosely.
issues="$(gh issue list --state open --limit 1000 --json number,title --jq '.[] | "\(.number) \(.title)"')"
open=""
while read -r number name; do
  # The lowest number, should there ever be two.
  if [[ "${name}" == "${title}" ]] && [[ -z "${open}" || "${number}" -lt "${open}" ]]; then
    open="${number}"
  fi
done <<< "${issues}"

if [[ "$1" == success ]]; then
  [[ -z "${open}" ]] || gh issue close "${open}" --comment "The mutation run passes again: ${RUN_URL}"
elif [[ -n "${open}" ]]; then
  gh issue comment "${open}" --body "The mutation run ${what} again: ${RUN_URL}"
else
  gh issue create --title "${title}" --body "The mutation run ${what}: ${RUN_URL}

The job's log says which packages regressed and lists the mutants that survived. The run's \`mutation-report\` artifact, if it got that far, has the details. This issue closes itself when a full run on the default branch passes."
fi
