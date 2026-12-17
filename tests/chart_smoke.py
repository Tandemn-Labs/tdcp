"""Exercise a fresh Helm release and its retained data in a temporary namespace."""

import subprocess
import sys
from contextlib import contextmanager
from uuid import uuid4

import grpc
from tandemn.resourcemap.v1alpha1 import resource_map_pb2, resource_map_service_pb2 as rpc
from tandemn.resourcemap.v1alpha1.resource_map_service_pb2_grpc import ResourceMapServiceStub


@contextmanager
def client(namespace):
    forward = subprocess.Popen(
        ["kubectl", "-n", namespace, "port-forward", "--address=127.0.0.1", "svc/rm-test", ":50051"],
        stdout=subprocess.PIPE, text=True,
    )
    try:
        line = forward.stdout.readline()
        if not line.startswith("Forwarding from "):
            raise RuntimeError(f"port-forward failed: {line}")
        with grpc.insecure_channel(line.split()[2]) as channel:
            yield ResourceMapServiceStub(channel)
    finally:
        forward.terminate()
        forward.wait()


def smoke(chart, previous=None):
    namespace = f"tdcp-smoke-{uuid4().hex[:10]}"
    helm = ["helm", "-n", namespace]
    wait = ["--wait", "--wait-for-jobs", "--timeout", "5m"]
    snapshot = resource_map_pb2.ClusterResourceMap(logical_counter=1)
    snapshot.cluster.cluster_id = "test-cluster"
    snapshot.collected_at.GetCurrentTime()
    subprocess.run(["kubectl", "create", "namespace", namespace], check=True)
    try:
        subprocess.run([*helm, "install", "test", previous or chart, *wait], check=True)
        with client(namespace) as stub:
            stub.SubmitClusterRM(rpc.SubmitClusterRMRequest(cluster_resource_map=snapshot), timeout=10)
            current = stub.GetCurrGlobalRM(rpc.GetCurrGlobalRMRequest(), timeout=10)
            replay = rpc.GetPastGlobalRMRequest(vector_clock=current.global_resource_map.vector_clock)

        subprocess.run([*helm, "upgrade", "test", chart, "--set", "resourceMap.clusterTimeout=3m", *wait], check=True)
        with client(namespace) as stub:
            assert list(stub.GetPastGlobalRM(replay, timeout=10).global_resource_map.cluster_resource_maps) == [snapshot]

        subprocess.run([*helm, "uninstall", "test", "--wait"], check=True)
        subprocess.run([*helm, "install", "test", chart, *wait], check=True)
        with client(namespace) as stub:
            assert list(stub.GetPastGlobalRM(replay, timeout=10).global_resource_map.cluster_resource_maps) == [snapshot]
    finally:
        subprocess.run(["kubectl", "delete", "namespace", namespace, "--wait=false"], check=True)


if __name__ == "__main__":
    smoke(*sys.argv[1:])
