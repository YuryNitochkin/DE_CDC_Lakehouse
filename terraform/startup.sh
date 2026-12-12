#!/bin/bash
set -e

# 1. Создаем swap-файл на 2 ГБ
if [ ! -f /swapfile ]; then
  fallocate -l 2G /swapfile
  chmod 600 /swapfile
  mkswap /swapfile
  swapon /swapfile
  echo '/swapfile none swap sw 0 0' | tee -a /etc/fstab
fi

# 2. Устанавливаем Docker и Docker Compose из стандартных репозиториев Debian 12
apt-get update
apt-get install -y ca-certificates curl gnupg git docker.io docker-compose

systemctl enable docker
systemctl start docker

# 3. Создаем рабочую директорию для сервисов
mkdir -p /opt/cdc-pipeline
chmod 777 /opt/cdc-pipeline
