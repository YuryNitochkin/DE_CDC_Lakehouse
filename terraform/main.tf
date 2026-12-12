terraform {
  required_version = ">= 1.5.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
}

provider "google" {
  project = var.project_id
  region  = var.region
  zone    = var.zone
}

resource "google_project_service" "apis" {
  for_each = toset([
    "compute",
    "bigquery",
    "storage",
    "iam"
  ])
  service            = "${each.key}.googleapis.com"
  disable_on_destroy = false
}

resource "google_compute_firewall" "allow_cdc_demo" {
  name    = "allow-cdc-demo-api"
  network = "default"

  allow {
    protocol = "tcp"
    ports    = ["8080"]
  }

  source_ranges = ["0.0.0.0/0"]
  target_tags   = ["cdc-vm"]

  depends_on = [google_project_service.apis]
}

resource "google_compute_instance" "cdc_vm" {
  name         = "cdc-lakehouse-vm"
  machine_type = "e2-micro"
  zone         = var.zone
  tags         = ["cdc-vm"]

  boot_disk {
    initialize_params {
      image = "debian-cloud/debian-12"
      size  = 30
      type  = "pd-standard"
    }
  }

  network_interface {
    network = "default"
    access_config {}
  }

  service_account {
    email  = google_service_account.cdc_vm_sa.email
    scopes = ["cloud-platform"]
  }

  metadata_startup_script = file("${path.module}/startup.sh")

  depends_on = [
    google_project_service.apis,
    google_service_account.cdc_vm_sa
  ]
}
