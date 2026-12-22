variable "project_id" {
  type = string
  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{4,28}[a-z0-9]$", var.project_id))
    error_message = "Provide the intended project ID."
  }
}

variable "region" {
  description = "Region of the service and the database. The database cannot be moved later."
  type        = string
  default     = "asia-northeast1"
  validation {
    condition     = can(regex("^[a-z]+-[a-z0-9]+[0-9]$", var.region))
    error_message = "Provide a GCP region."
  }
}

variable "name" {
  type    = string
  default = "rangle-motion"
  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{3,24}[a-z0-9]$", var.name))
    error_message = "Use 5 to 26 lowercase letters, digits and hyphens."
  }
}

variable "deployer_service_account" {
  description = "Existing identity that runs Terraform; it may act only as this service's runtime identity."
  type        = string
  validation {
    condition     = can(regex("^[a-z][a-z0-9-]+@[a-z][a-z0-9-]+\\.iam\\.gserviceaccount\\.com$", var.deployer_service_account))
    error_message = "Provide the existing execution service account email."
  }
}

variable "image_digest" {
  description = "Image built with RANGLE_MOTION=true, by digest. Null creates the database first."
  type        = string
  default     = null
  nullable    = true
  validation {
    condition     = var.image_digest == null ? true : can(regex("^[^@[:space:]]+@sha256:[0-9a-f]{64}$", var.image_digest))
    error_message = "Use an immutable image digest."
  }
}
