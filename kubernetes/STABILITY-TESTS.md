# Kubernetes Stability Tests

## 1. Overview

The application is deployed in the `cloud-storage` Kubernetes namespace with two backend replicas.

The purpose of these tests is to verify that both backend pods are healthy, that the Kubernetes Service can route requests to the application, and that the deployment recovers when a backend pod is deleted.

## 2. Pod Health Checks

Both backend pods were tested individually using the `/health` endpoint.

Command:

```bash
kubectl exec -n cloud-storage <pod-name> -- \
  wget -qO- http://127.0.0.1:8080/health
```

Expected response:

```json
{"status":"ok"}
```

Result: Both backend pods returned `{"status":"ok"}`.

## 3. Kubernetes Service

The Service endpoints were inspected:

```bash
kubectl get endpoints cloud-storage-app -n cloud-storage
```

Both backend pod IP addresses were registered on port 8080.

The application was accessed through the Service using port-forwarding:

```bash
kubectl port-forward -n cloud-storage service/cloud-storage-app 8080:8080
```

Health check:

```bash
curl -i http://127.0.0.1:8080/health
```

Result: HTTP 200 OK with `{"status":"ok"}`.

## 4. Pod Failure and Recovery

One backend pod was manually deleted to simulate a pod failure:

```bash
kubectl delete pod <pod-name> -n cloud-storage
```

While the pod was unavailable, the Service was tested again:

```bash
curl -i http://127.0.0.1:8080/health
```

Result: The Service continued returning HTTP 200 OK.

Kubernetes automatically created a replacement pod to maintain the desired replica count.

The rollout was verified using:

```bash
kubectl rollout status deployment/cloud-storage-app -n cloud-storage
```

Result: The deployment successfully rolled out, and both backend pods returned to `1/1 Running`.

## 5. Application Functionality After Recovery

A test user authenticated through the Kubernetes Service:

```text
POST /login
```

Result: Login succeeded and a valid session token was returned.

The authenticated file listing endpoint was then tested:

```bash
curl -sS -w '\nHTTP status: %{http_code}\n' \
  http://127.0.0.1:8080/files \
  -H "Authorization: Bearer <session-token>"
```

Result:

```json
[]
```

HTTP status: 200.

The empty list was expected for the test user.

This verified that authentication and the file listing endpoint continued to work through the Service after pod recovery.

## 6. Final Verification

The final pod status was checked:

```bash
kubectl get pods -n cloud-storage
```

Result:

- Two backend pods were `1/1 Running`.
- PostgreSQL was `1/1 Running`.
- No backend pod restarts were reported.

## 7. Conclusion

The tests demonstrated that:

- Both backend pods respond successfully to health checks.
- Both pods are registered as Service endpoints.
- The Service remains available when one backend pod is deleted.
- Kubernetes automatically replaces a deleted backend pod.
- The deployment returns to two healthy backend replicas.
- Login and file listing work through the Service after recovery.

These tests verify basic Kubernetes pod recovery and application availability. They do not constitute a full load test or prove traffic distribution between both replicas.
