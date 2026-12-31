# This repository's settings, as they were on GitHub when frip wrote this file.
# ./modules/repository has the rules every repository shares, and the default of
# each argument left out here.

module "podcast-creator" {
  source = "./modules/repository"

  name        = "podcast-creator"
  description = ""

  # The checks a pull request waits for, by job name, besides those of the shared
  # workflows, which the module adds. "Go checks" is named until ci-go.yml is on main.
  required_checks = [
    "Go checks",
  ]
}
