# AGENTS.md

This file is for coding agents. It is laid out as organization wide rules followed by repo-specific information.

## Organization guide

Context about Tandemn software is at tandemn.md

### Overall coding style
- Avoid clever one-liners that hurt readability.
- Use comments only for non-obvious operational logic, failure modes, or cross-service contracts. Do not comment what the code already says.
- Follow the existing local patterns before inventing a new one.
- Simplicity first. No features beyond what was asked. No abstractions for single-use code. No "flexibility" or "configurability" that wasn't requested. No error handling for impossible scenarios. Do not add unnecessary complexity in order to attain goals like scalability and security.
- Make only surgical changes. Touch only what is needed, don't improve or refractor anything that is not absolutely necessary.
- Ask questions for everything that is not clear from the prompt instead of assuming.
- When checking external repositories/dependencies code base, make sure you are looking at the right commit and version. Do not assume a markdown file is docs simply because it exists in some commit in the Git history.

### Repository Boundaries
- Do not commit credentials, .env files, generated caches, local Docker volumes, or large artifacts.

## Repo-specific guide

This repo is for the Tandemn control plane, a K8s installable component for customers to install into any K8s cluster that they choose to run as the global planner surface. This control plane also includes a PostgreSQL database instance shared among all services, with each service owning a database and schema within the shared instance. The key services in the control plane are: Koi, resource map service, chunk manager (for batched jobs), and a shared PostgreSQL instance.

Resource map service: This service ingests cluster-level resource maps from individual clusters, and produces a concatenated global resource map when queried by Koi. It uses gRPC.
