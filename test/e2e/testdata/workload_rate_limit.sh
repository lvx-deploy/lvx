#!/bin/sh
case "$1" in key) exit 0;; deploy) printf 'private-output\n'; exit 1;; esac
exit 1
