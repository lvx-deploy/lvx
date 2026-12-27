---
name: Inference configuration
about: Share settings that helped a model start on a particular GPU
title: ''
---

## What failed?

Give a short description of the symptom and the previous settings. Include the LVX Deploy version.
Only name a public model and revision if you can share them safely.

## What worked?

Paste the reviewed draft from `lvx ic contribute <id>`. Find the Local ID with `lvx ic list`. You
can also describe what changed in your own words. Include the runtime version, build instance type
and relevant runtime arguments. Replace placeholders only with values safe to share. Mention any
other changes and whether the cause is known.

## What did you verify?

Distinguish image build, service startup and successful requests. Include the service instance type
if you tested one. Filing this issue does not require repeating a billable deployment.

Omit credentials, account identifiers, project files, raw logs, private models and request contents.
Maintainers review submissions before adding fixes to the Community catalog.
