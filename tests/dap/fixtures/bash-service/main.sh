#!/usr/bin/env bash
printf '%s\n' "$$" > pid
printf 'TARGET_READY\n'
while true; do
  value=42
  printf '%s\n' "$value" > heartbeat
  sleep 0.025
done
