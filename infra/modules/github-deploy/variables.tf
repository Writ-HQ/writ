variable "name" {
  description = "Role name, for example writ-staging-github-deploy."
  type        = string
}

variable "github_repository" {
  description = "owner/name of the repository allowed to assume the role."
  type        = string
}

variable "github_subject_repository" {
  description = "The repository as GitHub's tokens name it, when that differs from github_repository: with immutable subject claims, owner@<owner id>/name@<repository id> (GET /repos/{owner}/{repo}/actions/oidc/customization/sub shows it). Null uses github_repository."
  type        = string
  default     = null
}

variable "branch" {
  description = "The branch whose jobs may assume the role (without a GitHub environment). Null: none."
  type        = string
  default     = "main"
}

variable "github_environment" {
  description = "The GitHub environment whose jobs may assume the role, such as production with required reviewers. Null: none."
  type        = string
  default     = null

  validation {
    condition     = var.github_environment != null || var.branch != null
    error_message = "Give a branch, a GitHub environment, or both: otherwise nothing can deploy."
  }
}

variable "create_oidc_provider" {
  description = "Create the account's GitHub OIDC provider. False if another environment in the same account already did."
  type        = bool
  default     = true
}

variable "ecr_repository_arns" {
  description = "Repositories the role may push to."
  type        = list(string)
}

variable "cluster_name" {
  type = string
}

variable "service_names" {
  description = "ECS services the role may update. A service that does not exist yet may be listed."
  type        = list(string)
}

variable "migration_task_family" {
  description = "The one task definition family the role may run."
  type        = string
}

variable "other_task_families" {
  description = "Further one-off task definition families the role may run, such as Zitadel's setup task. Never the bootstrap tasks."
  type        = list(string)
  default     = []
}

variable "passable_role_arns" {
  description = "Exactly the execution and task roles that deployed task definitions use."
  type        = list(string)
}

variable "task_family_prefix" {
  description = "Prefix shared by the environment's task definition families, for example writ-staging-."
  type        = string
}
