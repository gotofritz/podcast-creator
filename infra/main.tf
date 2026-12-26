# This repository's settings, as they were on GitHub when frip wrote this file.
# ./modules/repository has the rules every repository shares, and the default of
# each argument left out here.

module "podcast-creator" {
  source = "./modules/repository"

  name        = "podcast-creator"
  description = ""

  # The checks a pull request waits for, by job name. Rename a job here too, or
  # a pull request waits for a check that never reports.
  required_checks = [
    "Build & Test",
    "Conventional Commit title",
    "Lint",
    "Test Coverage",
  ]
}
