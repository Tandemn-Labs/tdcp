#!/bin/sh
set -eu
umask 077
export LC_ALL=C

log() {
    printf 'plan-publisher: %s\n' "$*" >&2
}

# TODO (hetarth): the issue with this file is that if github is down temporarily,
# it might not commit plans for the missed ticks
# it will not be problematic for functionality, but will be problematic 
# for provenance. Need some kind of queue based system that will keep on 
# queuing plans and commit them all at once when github is up.

case ${GIT_REPOSITORY:?Set GIT_REPOSITORY to a Git SSH remote} in
    ssh://?*/?*|?*@?*:?*) ;;
    *)
        log 'GIT_REPOSITORY must use SSH (user@host:path or ssh://user@host/path)'
        exit 1
        ;;
esac
# Restrict the transport Git actually uses, including after URL rewrites.
export GIT_ALLOW_PROTOCOL=ssh
branch=${GIT_BRANCH:-main}
ref=refs/heads/$branch
git check-ref-format "$ref"

for credential in ssh-privatekey known_hosts; do
    if [ ! -s "/gitops-credentials/$credential" ]; then
        log "Missing /gitops-credentials/$credential"
        exit 1
    fi
done

work=$(mktemp -d /workspace/plan-publisher.XXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 0' INT TERM
cd "$work"

# Kubernetes may mount the key group-readable; OpenSSH requires a private copy.
cat /gitops-credentials/ssh-privatekey > deploy-key
export GIT_SSH_COMMAND="ssh -F /dev/null -i '$work/deploy-key' \
-o IdentitiesOnly=yes -o IdentityAgent=none -o BatchMode=yes \
-o StrictHostKeyChecking=yes -o GlobalKnownHostsFile=/dev/null \
-o UserKnownHostsFile=/gitops-credentials/known_hosts \
-o ConnectTimeout=10 -o ServerAliveInterval=10 -o ServerAliveCountMax=2"
export GIT_AUTHOR_NAME=plan-publisher GIT_COMMITTER_NAME=plan-publisher
export GIT_AUTHOR_EMAIL=plan-publisher@tandemn.com GIT_COMMITTER_EMAIL=plan-publisher@tandemn.com

git init --quiet --bare --template='' repo
git -C repo remote add -- origin "$GIT_REPOSITORY"

snapshot_plans() {
    for file in /plans/*/plan.yaml /plans/.[!.]*/plan.yaml /plans/..?*/plan.yaml; do
        [ -f "$file" ] || continue
        dir=${file%/plan.yaml}
        cluster=${dir##*/}
        case $cluster in
            *[!A-Za-z0-9._~%-]*) log 'Invalid encoded cluster directory'; return 1 ;;
        esac
        if [ -L "$dir" ] || [ -L "$file" ]; then
            log 'Refusing a symlink in the plan export'
            return 1
        fi
        cp "$file" "scan/c-$cluster" || return 1
        sha256sum "scan/c-$cluster" || return 1
    done
}

plan_id() (
    id=$(CLUSTER_PATH=$1 yq eval-all -p yaml -o yaml -erM '
        (. as $doc ireduce ([]; . + [$doc])) | select(length == 1) | .[0] |
        select(.apiVersion == "planner.tandemn.com/v1alpha1" and .kind == "ClusterPlan" and
               .metadata.name == "koi" and .metadata.namespace == null and
               .spec."cluster-id" == (strenv(CLUSTER_PATH) | @urid) and
               (.spec.ranks | tag) == "!!seq" and (.spec."plan-id" | tag) == "!!int") |
        .spec."plan-id"
    ' "$2") || return 1
    case $id in
        0) ;;
        ''|0*|*[!0-9]*) return 1 ;;
    esac
    [ "$id" -ge 0 ] || return 1
    printf '%s\n' "$id"
)

publish() (
    latest=
    for file in scan/c-*; do
        cluster=${file#scan/c-}
        if ! id=$(plan_id "$cluster" "$file"); then
            log "Invalid ClusterPlan for $cluster"
            return 1
        fi
        if [ -z "$latest" ] || [ "$id" -gt "$latest" ]; then
            latest=$id
            : > batch || return 1
        fi
        if [ "$id" = "$latest" ]; then
            printf '%s\n' "$cluster" >> batch || return 1
        fi
    done

    # A bare index stages only plan blobs; the remote tree is never checked out.
    cd repo || return 1
    git fetch --quiet --no-tags origin "$ref" || return 1
    base=$(git rev-parse FETCH_HEAD) || return 1
    git read-tree "$base" || return 1
    changed=0
    while IFS= read -r cluster; do
        path=clusters/$cluster/plan.yaml
        blob=$(git hash-object -w --no-filters "../scan/c-$cluster") || return 1
        old=$(git ls-tree --format='%(objectmode) %(objectname)' "$base" -- "$path") || return 1
        case $old in
            '') ;;
            '100644 '*|'100755 '*)
                old_blob=${old#* }
                [ "$old_blob" != "$blob" ] || continue
                git cat-file blob "$old_blob" > ../old-plan.yaml || return 1
                if ! old_id=$(plan_id "$cluster" ../old-plan.yaml); then
                    log "Invalid published ClusterPlan for $cluster"
                    return 1
                fi
                if [ "$latest" -lt "$old_id" ]; then
                    log "Skipping stale batch $latest: $cluster already has plan $old_id in Git"
                    return 0
                fi
                if [ "$latest" = "$old_id" ]; then
                    log "Refusing conflicting contents for $cluster plan $latest"
                    return 1
                fi
                ;;
            *) log "Refusing non-file Git path: $path"; return 1 ;;
        esac
        git update-index --add --cacheinfo "100644,$blob,$path" || return 1
        changed=1
    done < ../batch

    [ "$changed" = 1 ] || return 0
    tree=$(git write-tree) || return 1
    commit=$(git commit-tree "$tree" -p "$base" -m "Publish Koi plan $latest") || return 1
    git push --quiet origin "$commit:$ref" || return 1
    log "Published plan $latest ($commit)"
)

previous=
published=
backoff=5
while :; do
    delay=5
    rm -rf scan
    mkdir scan
    if current=$(snapshot_plans); then
        # shortcut: two matching scans are not a fleet completion signal; upgrade when Koi emits one.
        if [ -n "$current" ] && [ "$current" = "$previous" ] && [ "$current" != "$published" ]; then
            if publish; then
                published=$current
                backoff=5
            else
                delay=$backoff
                backoff=$((backoff * 2))
                if [ "$backoff" -gt 60 ]; then backoff=60; fi
                log "Publication failed; retrying in ${delay}s"
            fi
        fi
        previous=$current
    else
        previous=
        log 'Could not read a stable plan export; retrying'
    fi
    sleep "$delay" &
    wait "$!"
done
