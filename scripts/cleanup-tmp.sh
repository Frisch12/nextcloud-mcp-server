#!/usr/bin/env bash
# Removes stale .tmp/ directories (tasks, sessions, external-context) from a project.
# Usage: ./scripts/cleanup-tmp.sh [--dry-run] [--days=N] [path]
#
# Options:
#   --dry-run    Print what would be deleted, but delete nothing
#   --days=N     Delete files older than N days (default: 7)
#   path         Project root to clean (default: current directory)

set -euo pipefail

# --- Defaults ---
DRY_RUN=false
DAYS=7
TARGET_DIR="${PWD}"

# --- Argument parsing ---
for arg in "$@"; do
  case "${arg}" in
    --dry-run)
      DRY_RUN=true
      ;;
    --days=*)
      DAYS="${arg#--days=}"
      if ! [[ "${DAYS}" =~ ^[0-9]+$ ]]; then
        echo "Error: --days must be a positive integer, got '${DAYS}'" >&2
        exit 1
      fi
      ;;
    -*)
      echo "Unknown option: ${arg}" >&2
      echo "Usage: $(basename "$0") [--dry-run] [--days=N] [path]" >&2
      exit 1
      ;;
    *)
      TARGET_DIR="${arg}"
      ;;
  esac
done

if [[ ! -d "${TARGET_DIR}" ]]; then
  echo "Error: directory does not exist: ${TARGET_DIR}" >&2
  exit 1
fi

# --- Subdirectories to clean inside .tmp/ ---
TMP_SUBDIRS=(
  "tasks"
  "sessions"
  "external-context"
)

# --- Cleanup ---
total_deleted=0

for subdir in "${TMP_SUBDIRS[@]}"; do
  target="${TARGET_DIR}/.tmp/${subdir}"
  if [[ ! -d "${target}" ]]; then
    continue
  fi

  # Find files older than N days
  while IFS= read -r -d '' file; do
    if [[ "${DRY_RUN}" == true ]]; then
      echo "[dry-run] Would delete: ${file}"
    else
      rm -f "${file}"
      echo "Deleted: ${file}"
    fi
    ((total_deleted++)) || true
  done < <(find "${target}" -type f -mtime +"${DAYS}" -print0)
done

# --- Summary ---
if [[ "${total_deleted}" -eq 0 ]]; then
  echo "Nothing to clean in ${TARGET_DIR}/.tmp/ (no files older than ${DAYS} days)."
elif [[ "${DRY_RUN}" == true ]]; then
  echo "[dry-run] Would delete ${total_deleted} file(s) older than ${DAYS} days."
else
  echo "Deleted ${total_deleted} file(s) older than ${DAYS} days."
fi
