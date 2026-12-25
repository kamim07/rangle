# Mock provider only: no credentials, API calls, state backend or real resources.
mock_provider "google" {}

variables {
  project_id               = "rangle-example-pilot"
  deployer_service_account = "terraform@rangle-example-pilot.iam.gserviceaccount.com"
}

run "database_comes_first" {
  command = plan
  assert {
    condition     = length(google_cloud_run_v2_service.app) == 0 && output.service.url == null
    error_message = "Without an image only the database and identities may be created."
  }
  assert {
    condition     = google_firestore_database.motion.point_in_time_recovery_enablement == "POINT_IN_TIME_RECOVERY_DISABLED" && google_firestore_database.motion.delete_protection_state == "DELETE_PROTECTION_ENABLED" && google_firestore_database.motion.location_id == "asia-northeast1"
    error_message = "Deleted recordings must not be recoverable, and the database must not be deleted by accident."
  }
  assert {
    condition     = google_firestore_field.take_expiry.collection == "motion_takes" && length(google_firestore_field.take_expiry.ttl_config) == 1 && alltrue([for name in ["sessions", "staff_sessions", "motion_keys"] : length(google_firestore_field.expiry[name].ttl_config) == 1])
    error_message = "Recordings, link keys and sessions must be removed after their time."
  }
  assert {
    condition     = toset(keys(google_firestore_field.take_content)) == toset(["motion", "report", "viewers", "notes", "label"]) && alltrue([for f in google_firestore_field.take_content : length(coalesce(f.index_config[0].indexes, [])) == 0])
    error_message = "The content of a recording must not be indexed."
  }
}

run "one_instance_with_its_own_database_only" {
  command = plan
  variables {
    image_digest = "asia-northeast1-docker.pkg.dev/rangle-example-pilot/release/server@sha256:0000000000000000000000000000000000000000000000000000000000000000"
  }
  assert {
    condition     = google_cloud_run_v2_service.app[0].scaling[0].max_instance_count == 1 && google_cloud_run_v2_service.app[0].template[0].scaling[0].max_instance_count == 1
    error_message = "Recording sessions live in one process; a second instance would lose phones."
  }
  assert {
    condition     = contains(google_cloud_run_v2_service.app[0].template[0].containers[0].args, "-motion") && contains(google_cloud_run_v2_service.app[0].template[0].containers[0].args, "-firestore-database=rangle-motion") && !contains(google_cloud_run_v2_service.app[0].template[0].containers[0].args, "-motion-demo")
    error_message = "Run the feature with accounts and the named database, never the demo without login."
  }
  assert {
    condition     = alltrue([for word in google_cloud_run_v2_service.app[0].template[0].containers[0].args : startswith(coalesce(word, "empty"), "-")])
    error_message = "Every argument must be one complete option: empty ones are lost on the way to the API."
  }
  assert {
    condition     = google_cloud_run_v2_service.app[0].template[0].containers[0].resources[0].cpu_idle == false
    error_message = "A calculation that outlives its request needs the processor."
  }
  assert {
    condition     = google_project_iam_member.runtime_data.condition[0].expression == "resource.name == 'projects/rangle-example-pilot/databases/rangle-motion'" && !contains(google_project_iam_custom_role.data.permissions, "datastore.entities.allocateIds")
    error_message = "The runtime identity may use this database only."
  }
}

run "reject_mutable_image" {
  command = plan
  variables { image_digest = "asia-northeast1-docker.pkg.dev/rangle-example-pilot/release/server:latest" }
  expect_failures = [var.image_digest]
}
