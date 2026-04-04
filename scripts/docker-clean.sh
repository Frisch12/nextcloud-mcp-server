#!/usr/bin/env bash
# Remove stopped containers, dangling images, unused volumes, and unused networks.
#
# Usage: ./scripts/docker-clean.sh [--all] [--dry-run]
#
# Options:
#   --all      Also remove all unused images (not just dangling ones).
#              Default: only dangling images are removed.
#   --dry-run  Show what would be removed without removing anything.

set -euo pipefail

ALL=false
DRY_RUN=false

for arg in "$@"; do
  case "${arg}" in
    --all)     ALL=true ;;
    --dry-run) DRY_RUN=true ;;
    *)
      echo "Unknown option: ${arg}" >&2
      echo "Usage: $(basename "$0") [--all] [--dry-run]" >&2
      exit 1
      ;;
  esac
done

# --- Verify docker is available ---
if ! command -v docker &>/dev/null; then
  echo "Error: docker is not installed or not in PATH." >&2
  exit 1
fi

if ! docker info &>/dev/null; then
  echo "Error: Docker daemon is not running." >&2
  exit 1
fi

echo "Docker cleanup${DRY_RUN:+ (dry-run)}${ALL:+ (--all images)}"
echo "═══════════════════════════════════"

# --- Stopped containers ---
echo ""
echo "Stopped containers:"
stopped="$(docker ps -aq --filter status=exited --filter status=created 2>/dev/null || true)"
if [[ -z "${stopped}" ]]; then
  echo "  None."
else
  echo "${stopped}" | while IFS= read -r id; do
    name="$(docker inspect --format '{{.Name}}' "${id}" 2>/dev/null | sed 's|^/||')"
    echo "  ${id:0:12}  ${name}"
  done
  if [[ "${DRY_RUN}" == false ]]; then
    docker rm ${stopped} > /dev/null
    echo "  Removed."
  fi
fi

# --- Images ---
echo ""
if [[ "${ALL}" == true ]]; then
  echo "Unused images (all):"
  images="$(docker images -aq --filter dangling=false 2>/dev/null || true)"
  # Exclude images used by running containers
  used="$(docker ps -q | xargs -r docker inspect --format '{{.Image}}' 2>/dev/null || true)"
  unused=""
  while IFS= read -r img; do
    if [[ -z "${used}" ]] || ! echo "${used}" | grep -q "${img}"; then
      unused="${unused} ${img}"
    fi
  done <<< "${images}"
  image_flag="--all"
else
  echo "Dangling images:"
  image_flag=""
fi

dangling="$(docker images -q --filter dangling=true 2>/dev/null || true)"
if [[ -z "${dangling}" ]]; then
  echo "  None."
else
  docker images --filter dangling=true --format "  {{.ID}}  {{.Repository}}:{{.Tag}}  {{.Size}}"
  if [[ "${DRY_RUN}" == false ]]; then
    docker rmi ${dangling} > /dev/null 2>&1 || true
    echo "  Removed."
  fi
fi

if [[ "${ALL}" == true ]]; then
  echo ""
  echo "All unused images:"
  unused_all="$(docker images -q --filter dangling=false 2>/dev/null || true)"
  if [[ -z "${unused_all}" ]]; then
    echo "  None."
  else
    docker images --filter dangling=false --format "  {{.ID}}  {{.Repository}}:{{.Tag}}  {{.Size}}" | head -20
    remaining="$(docker images -q --filter dangling=false | wc -l | tr -d ' ')"
    [[ "${remaining}" -gt 20 ]] && echo "  … and $((remaining - 20)) more"
    if [[ "${DRY_RUN}" == false ]]; then
      docker image prune --all --force > /dev/null 2>&1 || true
      echo "  Removed unused images."
    fi
  fi
fi

# --- Volumes ---
echo ""
echo "Unused volumes:"
volumes="$(docker volume ls -q --filter dangling=true 2>/dev/null || true)"
if [[ -z "${volumes}" ]]; then
  echo "  None."
else
  echo "${volumes}" | while IFS= read -r v; do echo "  ${v}"; done
  if [[ "${DRY_RUN}" == false ]]; then
    docker volume rm ${volumes} > /dev/null 2>&1 || true
    echo "  Removed."
  fi
fi

# --- Networks ---
echo ""
echo "Unused networks:"
networks="$(docker network ls -q --filter type=custom 2>/dev/null || true)"
unused_networks=""
while IFS= read -r net; do
  containers="$(docker network inspect "${net}" --format '{{len .Containers}}' 2>/dev/null || echo 0)"
  if [[ "${containers}" == "0" ]]; then
    name="$(docker network inspect "${net}" --format '{{.Name}}' 2>/dev/null)"
    unused_networks="${unused_networks} ${net}"
    echo "  ${net:0:12}  ${name}"
  fi
done <<< "${networks}"

if [[ -z "${unused_networks// }" ]]; then
  echo "  None."
elif [[ "${DRY_RUN}" == false ]]; then
  docker network prune --force > /dev/null 2>&1 || true
  echo "  Removed."
fi

# --- Summary ---
echo ""
echo "═══════════════════════════════════"
if [[ "${DRY_RUN}" == true ]]; then
  echo "Dry run complete — nothing was removed."
else
  echo "Done."
fi
