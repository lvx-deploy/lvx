#!/bin/bash
n=$(<"$TEST_DIR/launches")
printf '%s' "$((n+1))" >"$TEST_DIR/launches"
