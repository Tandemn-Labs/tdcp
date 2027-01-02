"""Exercise fresh installs, upgrades and retained data in temporary namespaces."""

import json
import subprocess
import sys
import time
from contextlib import contextmanager
from urllib.request import Request, urlopen
from uuid import uuid4

import grpc
from tandemn.resourcemap.v1alpha1 import resource_map_pb2, resource_map_service_pb2 as rpc
from tandemn.resourcemap.v1alpha1.resource_map_service_pb2_grpc import ResourceMapServiceStub

REQUIRED_VALUES = {
    "koi.prometheusURL": "http://127.0.0.1:9090",
    "koi.existingSecret": "koi-provider",
    "planPublisher.repository": "ssh://git@127.0.0.1:1/plans.git",
    "planPublisher.existingSecret": "gitops-credentials",
}


@contextmanager
def port_forward(namespace, service, port):
    forward = subprocess.Popen(
        ["kubectl", "-n", namespace, "port-forward", "--address=127.0.0.1", f"svc/{service}", f":{port}"],
        stdout=subprocess.PIPE, text=True,
    )
    try:
        line = forward.stdout.readline()
        if not line.startswith("Forwarding from "):
            raise RuntimeError(f"port-forward failed: {line}")
        yield line.split()[2]
    finally:
        forward.terminate()
        forward.wait()


@contextmanager
def client(namespace):
    with port_forward(namespace, "rm-test", 50051) as address, grpc.insecure_channel(address) as channel:
        yield ResourceMapServiceStub(channel)


def koi_request(address, path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    request = Request(f"http://{address}{path}", data=data, headers={"Content-Type": "application/json"})
    with urlopen(request, timeout=10) as response:
        return json.load(response)


def check_databases(namespace):
    psql = [
        "kubectl", "-n", namespace, "exec", "pg-test-0", "--",
        "psql", "-U", "postgres", "-d", "koi", "-Atc",
    ]
    query = """
        SELECT datname, pg_get_userbyid(datdba)
        FROM pg_database
        WHERE datname IN ('resource_map', 'koi') ORDER BY datname
    """
    owners = subprocess.check_output([*psql, query], text=True)
    assert owners.splitlines() == ["koi|koi_owner", "resource_map|resource_map_owner"], owners

    # /health can respond before the runner reads resource-map and commits its first plan.
    committed = "SELECT 1 FROM plans WHERE status = 'committed' LIMIT 1"
    deadline = time.monotonic() + 60
    while not subprocess.check_output([*psql, committed]):
        if time.monotonic() >= deadline:
            raise AssertionError("Koi did not commit a plan")
        time.sleep(1)


def smoke(chart, previous=None):
    namespace = f"tdcp-smoke-{uuid4().hex[:10]}"
    helm = ["helm", "-n", namespace]
    settings = ",".join(f"{key}={value}" for key, value in REQUIRED_VALUES.items())
    options = ["--set-string", settings, "--wait", "--wait-for-jobs", "--timeout", "5m"]
    snapshot = resource_map_pb2.ClusterResourceMap(logical_counter=1)
    snapshot.cluster.cluster_id = "test-cluster"
    snapshot.collected_at.GetCurrentTime()
    subprocess.run(["kubectl", "create", "namespace", namespace], check=True)
    try:
        subprocess.run([
            "kubectl", "-n", namespace, "create", "secret", "generic", "koi-provider",
            "--from-literal=OPENAI_API_KEY=test-only",
            "--from-literal=OPENAI_BASE_URL=http://127.0.0.1:8000/v1",
        ], check=True)
        gitops_secret = [
            "kubectl", "-n", namespace, "create", "secret", "generic", "gitops-credentials",
            "--from-literal=ssh-privatekey=test-only",
        ]
        if previous:
            gitops_secret.append("--from-literal=known_hosts=test-only")
        subprocess.run(gitops_secret, check=True)
        subprocess.run([*helm, "install", "test", previous or chart, *options], check=True)
        with client(namespace) as stub:
            stub.SubmitClusterRM(rpc.SubmitClusterRMRequest(cluster_resource_map=snapshot), timeout=10)
            current = stub.GetCurrGlobalRM(rpc.GetCurrGlobalRMRequest(), timeout=10)
            replay = rpc.GetPastGlobalRMRequest(vector_clock=current.global_resource_map.vector_clock)

        subprocess.run([*helm, "upgrade", "test", chart, "--set", "resourceMap.clusterTimeout=3m", *options], check=True)
        with client(namespace) as stub:
            assert list(stub.GetPastGlobalRM(replay, timeout=10).global_resource_map.cluster_resource_maps) == [snapshot]

        exec_koi = ["kubectl", "-n", namespace, "exec", "deployment/koi-test", "-c"]
        # Mirror Koi's owner-only plan permissions without exporting a plan.
        subprocess.run([
            *exec_koi, "koi", "--", "sh", "-ec",
            "umask 077; touch /plans/.mount-check; test ! -e /gitops-credentials/ssh-privatekey",
        ], check=True)
        subprocess.run([
            *exec_koi, "plan-publisher", "--", "sh", "-ec",
            "test -r /plans/.mount-check && ! touch /plans/.publisher-write-check 2>/dev/null"
            " && touch /workspace/.mount-check"
            " && test -r /gitops-credentials/ssh-privatekey && test ! -e /gitops-credentials/known_hosts",
        ], check=True)

        check_databases(namespace)
        with port_forward(namespace, "koi-test", 8080) as address:
            assert koi_request(address, "/health") == {"status": "ok"}
            assert koi_request(address, "/jobs") == {"jobs": []}
            submission = {
                "kind": "online",
                "spec": {
                    "model_id": "Qwen/Qwen2.5-7B-Instruct",
                    "job_intent": {
                        "isl_token_avg": 200,
                        "osl_token_avg": 100,
                        "target_p99_ttft_ms": 500,
                        "target_p99_tpot_ms": 50,
                    },
                },
            }
            job = koi_request(address, "/job", submission)
            job_id = job["job_id"]
            assert job["status"] == "queued"
            koi_request(address, f"/job_finish/{job_id}", {})

        subprocess.run([*helm, "uninstall", "test", "--wait"], check=True)
        subprocess.run([*helm, "install", "test", chart, *options], check=True)
        with client(namespace) as stub:
            assert list(stub.GetPastGlobalRM(replay, timeout=10).global_resource_map.cluster_resource_maps) == [snapshot]
        with port_forward(namespace, "koi-test", 8080) as address:
            assert koi_request(address, f"/job/{job_id}")["status"] == "finished"
    finally:
        subprocess.run(["kubectl", "delete", "namespace", namespace, "--wait=false"], check=True)


if __name__ == "__main__":
    chart, *previous = sys.argv[1:]
    for missing in REQUIRED_VALUES:
        settings = ",".join(f"{key}={value}" for key, value in REQUIRED_VALUES.items() if key != missing)
        result = subprocess.run(
            ["helm", "template", "test", chart, "--set-string", settings], capture_output=True, text=True,
        )
        assert result.returncode != 0 and missing in result.stderr, result.stderr

    smoke(chart)
    if previous:
        smoke(chart, *previous)
