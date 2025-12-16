package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"
)

// S3BucketSpec defines the desired state via ConfigMap annotations
const (
	AnnotationS3Bucket = "aws-operator/s3-bucket"
	AnnotationS3Region = "aws-operator/s3-region"
	AnnotationManaged  = "aws-operator/managed"
)

type AWSOperator struct {
	clientset *kubernetes.Clientset
	s3Client  *s3.Client
	namespace string
}

func NewAWSOperator(namespace string) (*AWSOperator, error) {
	// K8s client
	k8sConfig, err := getK8sConfig()
	if err != nil {
		return nil, fmt.Errorf("k8s config: %w", err)
	}
	clientset, err := kubernetes.NewForConfig(k8sConfig)
	if err != nil {
		return nil, fmt.Errorf("k8s clientset: %w", err)
	}

	// AWS client
	awsCfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		return nil, fmt.Errorf("aws config: %w", err)
	}
	s3Client := s3.NewFromConfig(awsCfg)

	return &AWSOperator{
		clientset: clientset,
		s3Client:  s3Client,
		namespace: namespace,
	}, nil
}

func getK8sConfig() (*rest.Config, error) {
	// Try in-cluster first
	if cfg, err := rest.InClusterConfig(); err == nil {
		return cfg, nil
	}
	// Fall back to kubeconfig
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		kubeconfig = os.Getenv("HOME") + "/.kube/config"
	}
	return clientcmd.BuildConfigFromFlags("", kubeconfig)
}

func (o *AWSOperator) Run(ctx context.Context) error {
	klog.Info("Starting AWS Operator")

	// Watch ConfigMaps with our annotation
	listWatch := &cache.ListWatch{
		ListFunc: func(options metav1.ListOptions) (runtime.Object, error) {
			return o.clientset.CoreV1().ConfigMaps(o.namespace).List(ctx, options)
		},
		WatchFunc: func(options metav1.ListOptions) (watch.Interface, error) {
			return o.clientset.CoreV1().ConfigMaps(o.namespace).Watch(ctx, options)
		},
	}

	_, controller := cache.NewInformer(
		listWatch,
		&corev1.ConfigMap{},
		time.Minute*5,
		cache.ResourceEventHandlerFuncs{
			AddFunc:    o.onAdd,
			UpdateFunc: o.onUpdate,
			DeleteFunc: o.onDelete,
		},
	)

	klog.Infof("Watching ConfigMaps in namespace: %s", o.namespace)
	controller.Run(ctx.Done())
	return nil
}

func (o *AWSOperator) onAdd(obj interface{}) {
	cm := obj.(*corev1.ConfigMap)
	if bucket, ok := cm.Annotations[AnnotationS3Bucket]; ok {
		klog.Infof("ConfigMap added: %s, S3 bucket: %s", cm.Name, bucket)
		o.reconcileS3Bucket(cm)
	}
}

func (o *AWSOperator) onUpdate(oldObj, newObj interface{}) {
	cm := newObj.(*corev1.ConfigMap)
	if bucket, ok := cm.Annotations[AnnotationS3Bucket]; ok {
		klog.Infof("ConfigMap updated: %s, S3 bucket: %s", cm.Name, bucket)
		o.reconcileS3Bucket(cm)
	}
}

func (o *AWSOperator) onDelete(obj interface{}) {
	cm := obj.(*corev1.ConfigMap)
	if bucket, ok := cm.Annotations[AnnotationS3Bucket]; ok {
		if cm.Annotations[AnnotationManaged] == "true" {
			klog.Infof("ConfigMap deleted: %s, cleaning up S3 bucket: %s", cm.Name, bucket)
			o.deleteS3Bucket(bucket)
		}
	}
}

func (o *AWSOperator) reconcileS3Bucket(cm *corev1.ConfigMap) {
	bucket := cm.Annotations[AnnotationS3Bucket]
	region := cm.Annotations[AnnotationS3Region]
	if region == "" {
		region = "us-east-1"
	}

	ctx := context.Background()

	// Check if bucket exists
	_, err := o.s3Client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &bucket})
	if err != nil {
		// Create bucket
		klog.Infof("Creating S3 bucket: %s in %s", bucket, region)
		input := &s3.CreateBucketInput{Bucket: &bucket}
		if region != "us-east-1" {
			input.CreateBucketConfiguration = &s3types.CreateBucketConfiguration{
				LocationConstraint: s3types.BucketLocationConstraint(region),
			}
		}
		if _, err := o.s3Client.CreateBucket(ctx, input); err != nil {
			klog.Errorf("Failed to create bucket %s: %v", bucket, err)
			return
		}
		klog.Infof("Created S3 bucket: %s", bucket)
	} else {
		klog.Infof("S3 bucket %s already exists", bucket)
	}
}

func (o *AWSOperator) deleteS3Bucket(bucket string) {
	ctx := context.Background()
	klog.Infof("Deleting S3 bucket: %s", bucket)
	if _, err := o.s3Client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: &bucket}); err != nil {
		klog.Errorf("Failed to delete bucket %s: %v", bucket, err)
		return
	}
	klog.Infof("Deleted S3 bucket: %s", bucket)
}

func main() {
	namespace := os.Getenv("WATCH_NAMESPACE")
	if namespace == "" {
		namespace = "default"
	}

	operator, err := NewAWSOperator(namespace)
	if err != nil {
		klog.Fatalf("Failed to create operator: %v", err)
	}

	ctx := context.Background()
	if err := operator.Run(ctx); err != nil {
		klog.Fatalf("Operator failed: %v", err)
	}
}
