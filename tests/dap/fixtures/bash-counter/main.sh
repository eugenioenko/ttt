#!/usr/bin/env bash
increment() {
  local value=$1
  count=$((value + 1))
}

count=41
count=$((count + 1))
increment "$count"
printf 'count = %s\n' "$count"
