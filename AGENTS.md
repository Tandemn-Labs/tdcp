# AGENTS.md

This file is for coding agents. It is laid out as organization wide rules followed by repo-specific information.

## Organization guide

Tandemn aims to be a global LLM planner that plans LLM deployments across multiple K8s clusters and different accelerators. The central planning algorithm, Koi, plans using an adaptive algorithm that continuously takes into account new information and re-plans every tick. Koi takes in 3 inputs: (1) Jobs, (2) Metrics, (3) Live resource map (compute resources + status of jobs); and produces GlobalPlan (Combination of ClusterPlan(s)). 

The ClusterPlan(s) are consumed by a per-cluster Tandemn K8s operator, which will also report the cluster-level resource map. Koi runs as one component within a broader Tandemn control plane, which is a K8s installable component (e.g. Helm chart). A Tandemn reference installation will include installing the Tandemn control plane in a chosen master K8s cluster, and a Tandemn K8s operator in each worker cluster.

### Overall coding style
- Avoid clever one-liners that hurt readability.
- Use comments only for non-obvious operational logic, failure modes, or cross-service contracts. Do not comment what the code already says.
- Follow the existing local patterns before inventing a new one.
- Simplicity first. No features beyond what was asked. No abstractions for single-use code. No "flexibility" or "configurability" that wasn't requested. No error handling for impossible scenarios. Do not add unnecessary complexity in order to attain goals like scalability and security.
- Make only surgical changes. Touch only what is needed, don't improve or refractor anything that is not absolutely necessary.
- Ask questions for everything that is not clear from the prompt instead of assuming.

### Repository Boundaries
- Do not commit credentials, .env files, generated caches, local Docker volumes, or large artifacts.

## Repo-specific guide

This repo is for the Tandemn control plane, a K8s installable component for customers to install into any K8s cluster that they choose to run as the global planner surface. This control plane also includes a PostgreSQL database instance shared among all services, with each service owning a database and schema within the shared instance. The key services in the control plane are: Koi, resource map service. 

Resource map service: This service ingests cluster-level resource maps from individual clusters, and produces a concatenated global resource map when queried by Koi. It uses gRPC.
