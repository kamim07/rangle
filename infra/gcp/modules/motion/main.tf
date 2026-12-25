# The motion replay alone, for a pilot: one small service and one database.
# There is no load balancer, CDN or GPU, so an idle month costs next to nothing.
locals {
  labels = { application = var.name, managed_by = "terraform" }
  # Fields that no query uses. Without an exemption Firestore would index the
  # recorded movement and the notes a second time.
  unindexed = toset(["motion", "report", "viewers", "notes", "label"])
}

resource "google_project_service" "required" {
  for_each           = toset(["firestore.googleapis.com", "iam.googleapis.com", "run.googleapis.com"])
  project            = var.project_id
  service            = each.key
  disable_on_destroy = false
}

resource "google_service_account" "runtime" {
  project      = var.project_id
  account_id   = "${var.name}-run"
  display_name = "Motion replay runtime"
  depends_on   = [google_project_service.required]
}

resource "google_service_account_iam_member" "runtime_deployer" {
  service_account_id = google_service_account.runtime.name
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${var.deployer_service_account}"
}

# No point-in-time recovery and no backups: a deleted recording must not come
# back. The price is that a mistake cannot be undone either. For one hour the
# database itself still answers reads of the past; that cannot be switched off.
resource "google_firestore_database" "motion" {
  project                           = var.project_id
  name                              = var.name
  location_id                       = var.region
  type                              = "FIRESTORE_NATIVE"
  database_edition                  = "STANDARD"
  concurrency_mode                  = "PESSIMISTIC"
  app_engine_integration_mode       = "DISABLED"
  point_in_time_recovery_enablement = "POINT_IN_TIME_RECOVERY_DISABLED"
  delete_protection_state           = "DELETE_PROTECTION_ENABLED"
  deletion_policy                   = "PREVENT"
  depends_on                        = [google_project_service.required]
  # A destroy that forgets the database would leave every recording behind and
  # take away its expiry. See docs/motion-replay.md for how to end a pilot.
  lifecycle { prevent_destroy = true }
}

# TTL only tidies up, often a day late. The server itself refuses anything
# expired. An empty index_config exempts the time from single-field indexing.
resource "google_firestore_field" "expiry" {
  for_each   = toset(["sessions", "staff_sessions", "motion_keys"])
  project    = var.project_id
  database   = google_firestore_database.motion.name
  collection = each.key
  field      = "expires_at"
  ttl_config {}
  index_config {}
}

resource "google_firestore_field" "take_expiry" {
  project    = var.project_id
  database   = google_firestore_database.motion.name
  collection = "motion_takes"
  field      = "expires_at"
  ttl_config {}
  index_config {}
}

resource "google_firestore_field" "take_content" {
  for_each   = local.unindexed
  project    = var.project_id
  database   = google_firestore_database.motion.name
  collection = "motion_takes"
  field      = each.key
  index_config {}
}

resource "google_project_iam_custom_role" "data" {
  project = var.project_id
  role_id = replace("${var.name}_data", "-", "_")
  title   = "Motion replay document access"
  permissions = [
    "datastore.databases.get",
    "datastore.entities.create",
    "datastore.entities.delete",
    "datastore.entities.get",
    "datastore.entities.list",
    "datastore.entities.update",
  ]
  depends_on = [google_project_service.required]
}

resource "google_project_iam_member" "runtime_data" {
  project = var.project_id
  role    = google_project_iam_custom_role.data.name
  member  = "serviceAccount:${google_service_account.runtime.email}"
  condition {
    title      = "only_the_motion_database"
    expression = "resource.name == 'projects/${var.project_id}/databases/${google_firestore_database.motion.name}'"
  }
}

resource "google_cloud_run_v2_service" "app" {
  count               = var.image_digest == null ? 0 : 1
  project             = var.project_id
  name                = var.name
  location            = var.region
  deletion_protection = true
  # Reached at its run.app address: HTTPS is required for the camera, a load
  # balancer is not.
  ingress              = "INGRESS_TRAFFIC_ALL"
  invoker_iam_disabled = true
  labels               = local.labels

  # Phones and the person in charge meet in the memory of one process.
  scaling {
    min_instance_count = 0
    max_instance_count = 1
  }
  template {
    service_account       = google_service_account.runtime.email
    execution_environment = "EXECUTION_ENVIRONMENT_GEN2"
    # Loading the pose model takes a slow phone more than a minute.
    timeout                          = "300s"
    max_instance_request_concurrency = 40
    scaling {
      min_instance_count = 0
      max_instance_count = 1
    }
    containers {
      image = var.image_digest
      # One word per option: an empty word of its own would not survive the way
      # to the API, and the next option would become its value.
      args = [
        "-listen=0.0.0.0:8080", "-ui-root=/app/web", "-private-scene-root=", "-motion",
        "-firestore-project=${var.project_id}", "-firestore-database=${google_firestore_database.motion.name}",
      ]
      ports { container_port = 8080 }
      resources {
        limits = { cpu = "1", memory = "512Mi" }
        # A calculation goes on when the request that started it has ended. With
        # an idle processor it would stand still and block everybody's next one.
        cpu_idle          = false
        startup_cpu_boost = true
      }
      startup_probe {
        period_seconds    = 5
        timeout_seconds   = 2
        failure_threshold = 20
        http_get { path = "/healthz" }
      }
    }
  }
  traffic {
    type    = "TRAFFIC_TARGET_ALLOCATION_TYPE_LATEST"
    percent = 100
  }
  depends_on = [google_project_iam_member.runtime_data, google_service_account_iam_member.runtime_deployer]
}
