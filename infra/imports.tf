# What the repository already had on GitHub, adopted into Terraform's state by
# the first apply. After that, these blocks do nothing and can go.

import {
  to = module.podcast-creator.github_repository.this
  id = "podcast-creator"
}

import {
  to = module.podcast-creator.github_branch_default.this
  id = "podcast-creator"
}
