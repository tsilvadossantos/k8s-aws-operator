# K8s AWS Operator

Kubernetes operator that manages AWS S3 buckets based on ConfigMap annotations.

## Quick Start

```bash
# Build
go build -o operator .

# Run locally
export KUBECONFIG=~/.kube/config
export AWS_REGION=us-east-1
./operator
```

## How It Works

Add annotations to ConfigMaps to manage S3 buckets:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: my-app
  annotations:
    aws-operator/s3-bucket: "my-bucket-name"
    aws-operator/s3-region: "us-west-2"
    aws-operator/managed: "true"
```

| Annotation | Description |
|------------|-------------|
| `aws-operator/s3-bucket` | S3 bucket name to create |
| `aws-operator/s3-region` | AWS region (default: us-east-1) |
| `aws-operator/managed` | Delete bucket on ConfigMap deletion |

## Deploy

```bash
kubectl apply -f deploy.yaml
kubectl apply -f example.yaml
```

## Extend

- Add DynamoDB table management
- Add SQS queue creation
- Implement CRDs for better type safety
