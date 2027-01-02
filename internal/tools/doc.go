// Package tools hosts the tool registry, JSON schemas, policies and the
// concrete tool implementations: read_file, write_file, edit_file,
// run_command, the scheduling tools, and get_world_model/update_world_model.
//
// This package is the single source of truth for what tools exist, what
// their argument shapes are, and what policy decisions apply. The MCP
// shim holds no policy (see plan/architecture.md §2) — every allow/deny
// decision lives here.
package tools
