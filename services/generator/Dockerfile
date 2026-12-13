FROM python:3.11-alpine
WORKDIR /app
RUN pip install --no-cache-dir google-cloud-bigquery requests
COPY generator .
EXPOSE 8080
CMD ["./generator"]