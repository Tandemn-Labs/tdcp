import time

import grpc
from google.protobuf.timestamp_pb2 import Timestamp
from tandemn.resourcemap.v1alpha1 import resource_map_pb2 as rm
from tandemn.resourcemap.v1alpha1 import resource_map_service_pb2 as service
from tandemn.resourcemap.v1alpha1.resource_map_service_pb2_grpc import ResourceMapServiceStub


def main():
    cluster_ids = ["rm-test-1", "rm-test-2", "rm-test-3"]
    collected_at = Timestamp()
    collected_at.GetCurrentTime()
    logical_counter = time.time_ns()

    with grpc.insecure_channel("127.0.0.1:50051") as channel:
        stub = ResourceMapServiceStub(channel)
        for cluster_id in cluster_ids:
            cluster_resource_map = rm.ClusterResourceMap(
                cluster=rm.ClusterIdentity(cluster_id=cluster_id),
                collected_at=collected_at,
                logical_counter=logical_counter,
            )
            stub.SubmitClusterRM(
                service.SubmitClusterRMRequest(
                    cluster_resource_map=cluster_resource_map
                )
            )

        response = stub.GetCurrGlobalRM(service.GetCurrGlobalRMRequest())

    returned_ids = {
        snapshot.cluster.cluster_id
        for snapshot in response.global_resource_map.cluster_resource_maps
    }
    print(f"Submitted cluster IDs: {cluster_ids}")
    print(f"Returned cluster IDs: {sorted(returned_ids)}")
    assert set(cluster_ids) <= returned_ids, "Not all submitted clusters were returned"


if __name__ == "__main__":
    main()
