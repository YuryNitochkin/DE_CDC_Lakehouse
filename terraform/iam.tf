resource "google_service_account" "cdc_vm_sa" {
  account_id   = "cdc-vm-worker"
  display_name = "Service Account for CDC VM"
  depends_on   = [google_project_service.apis]
}

resource "google_project_iam_member" "vm_bq_data_editor" {
  project = var.project_id
  role    = "roles/bigquery.dataEditor"
  member  = "serviceAccount:${google_service_account.cdc_vm_sa.email}"
}

resource "google_project_iam_member" "vm_bq_job_user" {
  project = var.project_id
  role    = "roles/bigquery.jobUser"
  member  = "serviceAccount:${google_service_account.cdc_vm_sa.email}"
}
