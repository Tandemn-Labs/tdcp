import time

import grpc
from google.protobuf.timestamp_pb2 import Timestamp
from tandemn.resourcemap.v1alpha1 import resource_map_pb2 as rm
from tandemn.resourcemap.v1alpha1 import resource_map_service_pb2 as service
from tandemn.resourcemap.v1alpha1.resource_map_service_pb2_grpc import ResourceMapServiceStub


def main():

    with grpc.insecure_channel("127.0.0.1:50051") as channel:
        stub = ResourceMapServiceStub(channel)
        response = stub.GetCurrGlobalRM(service.GetCurrGlobalRMRequest())

    print(response.global_resource_map)


if __name__ == "__main__":
    main()
