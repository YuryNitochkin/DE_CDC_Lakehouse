# Сервисный аккаунт для ВМ
resource "google_service_account" "cdc_vm_sa" {
  account_id   = "cdc-vm-worker"
  display_name = "Service Account for CDC VM"
  depends_on   = [google_project_service.apis]
}

# Сервисный аккаунт для Reverse ETL из Databricks в BigQuery
resource "google_service_account" "databricks_bq_sa" {
  account_id   = "databricks-bq-writer"
  display_name = "Databricks Reverse ETL Writer to BigQuery"
  depends_on   = [google_project_service.apis]
}

resource "google_project_iam_member" "dbx_bq_data_editor" {
  project = var.project_id
  role    = "roles/bigquery.dataEditor"
  member  = "serviceAccount:${google_service_account.databricks_bq_sa.email}"
}

resource "google_project_iam_member" "dbx_bq_job_user" {
  project = var.project_id
  role    = "roles/bigquery.jobUser"
  member  = "serviceAccount:${google_service_account.databricks_bq_sa.email}"
}

resource "google_project_iam_member" "dbx_gcs_admin" {
  project = var.project_id
  role    = "roles/storage.objectAdmin"
  member  = "serviceAccount:${google_service_account.databricks_bq_sa.email}"
}
