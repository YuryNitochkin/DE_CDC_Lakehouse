resource "google_storage_bucket" "staging_bucket" {
  name                        = var.bucket_name
  location                    = var.region
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true
  force_destroy               = true

  lifecycle_rule {
    condition {
      age = 7
    }
    action {
      type = "Delete"
    }
  }

  depends_on = [google_project_service.apis]
}

resource "google_bigquery_dataset" "gold_dataset" {
  dataset_id                 = "cdc_gold"
  friendly_name              = "Gold Analytics Marts"
  description                = "Витрины данных из Databricks Gold для Looker Studio"
  location                   = var.region
  delete_contents_on_destroy = true

  depends_on = [google_project_service.apis]
}
