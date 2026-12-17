# S550: remove the unused Dockge stack

## Goal
Close threat-model gap G-6 by deletion (owner decision 2026-12-17).

## Changes
- `internal/docker/dockge.go`: deleted `DockgeStack`, `checkDockgeStack`, `WriteDockgeStack`, `DockgeDeployDefinition` and `DockgeImage`. They published 5001 on all host interfaces, mounted the Docker socket, and left the login to the first visitor. No product code called them.
- Kept: the route assessment (`DockgeDefaultHostname`, `DockgeRouteFor`, `DockgeInstalled`), `GET /api/v1/dockge`, and the Advanced page link. They describe a Dockge the owner runs themselves.
- THREAT_MODEL, DEVELOPMENT, DEFERRED and BACKLOG updated.

## Tests
Removed the tests for the deleted functions. The route and installed tests remain.
