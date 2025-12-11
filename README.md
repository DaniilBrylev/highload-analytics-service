# Highload Analytics Service (Go + Redis + Kubernetes)

Высоконагруженный сервис на **Go 1.22**, предназначенный для:

- приёма потоковых метрик (CPU, RPS);
- хранения данных в **Redis**;
- выполнения аналитики в реальном времени (скользящее окно, среднее, стандартное отклонение, z-score);
- экспорта метрик в **Prometheus**;
- горизонтального автоскейлинга в **Kubernetes** через **HPA**.

Проект выполнен в рамках курса **«Высоконагруженные системы»**.

---

## Содержание

- Функциональность
- Технологический стек
- Структура проекта
- Локальный запуск (Go)
- Запуск в Docker
- Запуск в Kubernetes
- REST API
- Аналитика нагрузки
- Мониторинг: Prometheus и Grafana
- Нагрузочное тестирование (Locust)
- Troubleshooting
- Материалы проекта
- Автор

---

## Функциональность

### REST API

Сервис предоставляет HTTP API:

- `POST /ingest` — приём метрик нагрузки;
- `GET /analyze` — аналитика по последним событиям;
- `GET /healthz` — проверка здоровья сервиса;
- `GET /metrics` — метрики в формате Prometheus.

### Встроенная аналитика нагрузки

- Rolling window: последние **50** значений;
- Среднее значение RPS (avg);
- Стандартное отклонение (stddev);
- z-score для последнего значения;
- `is_last_anomaly` — последняя точка является аномальной;
- `anomaly_rate` — доля аномалий в окне.

---

## Технологический стек

- Go 1.22  
- Redis  
- Kubernetes + HPA  
- Prometheus / Grafana  
- Docker  
- Locust  

---

## Структура проекта

```
highload-service/
├── cmd/
│   └── server/
│       └── main.go
├── go.mod
├── go.sum
├── Dockerfile
├── locustfile.py
└── k8s/
    ├── namespace.yaml
    ├── redis-deployment.yaml
    ├── app-deployment.yaml
    ├── app-service.yaml
    ├── hpa.yaml
    └── ingress.yaml
```

---

## Локальный запуск (Go)

```
go mod download
go run cmd/server/main.go
```

Сервис доступен по адресу:  
`http://localhost:8090`

---

## Запуск в Docker

```
docker build -t highload-service .
docker run -p 8090:8090 highload-service
```

---

## Запуск в Kubernetes

```
kubectl apply -f k8s/namespace.yaml
kubectl apply -f k8s/redis-deployment.yaml
kubectl apply -f k8s/app-deployment.yaml
kubectl apply -f k8s/app-service.yaml
kubectl apply -f k8s/hpa.yaml
```

Проверка:

```
kubectl get pods -n highload
kubectl get hpa -n highload
```

---

## REST API

### POST /ingest

```
{
  "timestamp": 1710000000,
  "cpu": 0.5,
  "rps": 120
}
```

Пример:

```
curl -X POST http://localhost:8090/ingest   -H "Content-Type: application/json"   -d '{"cpu":0.9,"rps":200}'
```

---

### GET /analyze

```
{
  "count": 50,
  "avg_rps": 140.5,
  "std_rps": 18,
  "last_rps": 165,
  "last_zscore": 1.37,
  "is_last_anomaly": false,
  "anomaly_rate": 0.04
}
```

---

## Мониторинг

Prometheus endpoint:

```
http://localhost:8090/metrics
```

Grafana dashboards:

- RPS
- latency
- anomaly_rate
- anomaly_count

---

## Нагрузочное тестирование (Locust)

Запуск:

```
locust -f locustfile.py --host http://localhost:8090
```

Цели:

- ≥ **1000 RPS**
- latency **< 50 ms**
- масштабирование до **4 реплик** в Kubernetes

---

## Troubleshooting

### HPA не масштабируется

```
kubectl top pods
kubectl get pods -n kube-system
```

### Ошибки Locust

```
kubectl port-forward svc/go-service 8090:80
```

### Redis не отвечает

```
kubectl logs redis-<pod> -n highload
```

---

## Материалы

- Отчёт (DOCX/PDF)
- Презентация (PPTX)
- Исходный код
- Kubernetes-манифесты

---

## Автор

**Брылёв Даниил Вячеславович**  

