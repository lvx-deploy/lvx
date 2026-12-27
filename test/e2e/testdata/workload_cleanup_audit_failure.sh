#!/bin/sh
printf '%s\n' "$*" >> "$WORKLOAD_TEST_TRACE"
case "$*" in 'project audit') exit 1;; *) exit 0;; esac
