#!/bin/sh
# Static instructions for clients that still request this endpoint.
printf '%s\n' '{"protocol":1,"status":"manual","message":"Use a locally verified Cage release or reviewed source checkout. Read https://claude-cage.com/agent.md","next_action":"verify_local_asset"}'
