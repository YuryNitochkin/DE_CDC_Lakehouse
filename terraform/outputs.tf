output "vm_external_ip" {
  description = "Внешний IP-адрес ВМ"
  value       = google_compute_instance.cdc_vm.network_interface[0].access_config[0].nat_ip
}

output "gcs_bucket_name" {
  description = "Имя созданного бакета GCS"
  value       = google_storage_bucket.staging_bucket.name
}

output "bigquery_gold_dataset" {
  description = "Датасет BigQuery для Gold-витрин"
  value       = "${var.project_id}.${google_bigquery_dataset.gold_dataset.dataset_id}"
}

output "databricks_sa_email" {
  description = "Email сервисного аккаунта для записи из Databricks в BQ"
  value       = google_service_account.databricks_bq_sa.email
}
