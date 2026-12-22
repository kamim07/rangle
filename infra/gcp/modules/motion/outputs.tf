output "service" {
  value = {
    url      = one(google_cloud_run_v2_service.app[*].uri)
    database = google_firestore_database.motion.name
    image    = var.image_digest
  }
}
