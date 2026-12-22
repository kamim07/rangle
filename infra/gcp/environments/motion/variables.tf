# Validation lives in modules/motion.
variable "terraform_service_account" {
  description = "Existing execution identity; must match this root's GCS backend identity."
  type        = string
}
variable "project_id" { type = string }
variable "region" {
  type    = string
  default = "asia-northeast1"
}
variable "image_digest" {
  description = "Null until an image built with RANGLE_MOTION=true exists."
  type        = string
  default     = null
  nullable    = true
}
