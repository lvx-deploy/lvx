#!/bin/sh
case "$*" in 'project audit') printf 'No orphaned resources found\n';; 'aws purge '*) printf 'No candidates found by the checks performed\n';; esac
exit 0
