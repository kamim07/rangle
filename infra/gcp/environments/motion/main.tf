provider "google" {
  project                     = var.project_id
  region                      = var.region
  impersonate_service_account = var.terraform_service_account
}

module "motion" {
  source                   = "../../modules/motion"
  project_id               = var.project_id
  region                   = var.region
  deployer_service_account = var.terraform_service_account
  image_digest             = var.image_digest
}

output "service" { value = module.motion.service }
