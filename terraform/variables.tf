variable "project_id" {
  description = "GCP Project ID"
  type        = string
  default     = "de-cdc-lakehouse"
}

variable "region" {
  description = "GCP Region (us-central1 входит в Always Free)"
  type        = string
  default     = "us-central1"
}

variable "zone" {
  description = "GCP Zone"
  type        = string
  default     = "us-central1-a"
}

variable "bucket_name" {
  description = "Уникальное имя бакета GCS"
  type        = string
  default     = "de-cdc-lakehouse-staging-675548863241"
}
