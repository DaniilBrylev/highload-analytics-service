from locust import HttpUser, task, constant_throughput
import time


class MetricsUser(HttpUser):
    wait_time = constant_throughput(20)  # 20 requests/sec per user; scale users for total RPS

    @task
    def send_metric(self):
        payload = {
            "timestamp": int(time.time()),
            "cpu": 50.0,
            "rps": 800.0,
        }
        self.client.post("/ingest", json=payload, name="ingest")
