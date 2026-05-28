package parser

import (
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Service struct {
	Name      string
	Namespace string
	Type      string
	Ports     []int32
	Selector  map[string]string
}

type Deployment struct {
	Name         string
	Namespace    string
	Labels       map[string]string
	EnvVars      map[string]string
	Annotations  map[string]string
	Containers   []Container
}

type Container struct {
	Name    string
	Image   string
	EnvVars map[string]string
}

type K8sResources struct {
	Services    []Service
	Deployments []Deployment
}

type Dependency struct {
	From string
	To   string
}

func ParseYAMLDir(dir string) (*K8sResources, []Dependency, error) {
	resources := &K8sResources{
		Services:    make([]Service, 0),
		Deployments: make([]Deployment, 0),
	}
	dependencies := make([]Dependency, 0)

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if info.IsDir() {
			return nil
		}

		if !strings.HasSuffix(strings.ToLower(path), ".yaml") &&
			!strings.HasSuffix(strings.ToLower(path), ".yml") {
			return nil
		}

		rs, deps, err := parseYAMLFile(path)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}

		resources.Services = append(resources.Services, rs.Services...)
		resources.Deployments = append(resources.Deployments, rs.Deployments...)
		dependencies = append(dependencies, deps...)

		return nil
	})

	if err != nil {
		return nil, nil, err
	}

	return resources, dependencies, nil
}

func parseYAMLFile(path string) (*K8sResources, []Dependency, error) {
	data, err := ioutil.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}

	resources := &K8sResources{
		Services:    make([]Service, 0),
		Deployments: make([]Deployment, 0),
	}
	dependencies := make([]Dependency, 0)

	docs := strings.Split(string(data), "\n---\n")
	for _, doc := range docs {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}

		var obj map[string]interface{}
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			continue
		}

		kind, ok := obj["kind"].(string)
		if !ok {
			continue
		}

		metadata, ok := obj["metadata"].(map[string]interface{})
		if !ok {
			continue
		}

		name := getString(metadata, "name")
		namespace := getString(metadata, "namespace")
		if namespace == "" {
			namespace = "default"
		}

		switch kind {
		case "Service":
			svc := parseService(obj, name, namespace)
			resources.Services = append(resources.Services, svc)

		case "Deployment", "StatefulSet", "DaemonSet":
			dep, deps := parseWorkload(obj, name, namespace)
			resources.Deployments = append(resources.Deployments, dep)
			dependencies = append(dependencies, deps...)
		}
	}

	return resources, dependencies, nil
}

func parseService(obj map[string]interface{}, name, namespace string) Service {
	svc := Service{
		Name:      name,
		Namespace: namespace,
		Type:      "ClusterIP",
		Selector:  make(map[string]string),
		Ports:     make([]int32, 0),
	}

	if obj == nil {
		return svc
	}

	spec, ok := obj["spec"].(map[string]interface{})
	if !ok || spec == nil {
		return svc
	}

	if svcType, ok := spec["type"].(string); ok {
		svc.Type = svcType
	}

	if selector, ok := spec["selector"].(map[string]interface{}); ok && selector != nil {
		for k, v := range selector {
			svc.Selector[k] = fmt.Sprintf("%v", v)
		}
	}

	if ports, ok := spec["ports"].([]interface{}); ok && ports != nil {
		for _, p := range ports {
			if portMap, ok := p.(map[string]interface{}); ok && portMap != nil {
				if port, ok := portMap["port"].(int); ok {
					svc.Ports = append(svc.Ports, int32(port))
				}
			}
		}
	}

	return svc
}

func parseWorkload(obj map[string]interface{}, name, namespace string) (Deployment, []Dependency) {
	dep := Deployment{
		Name:         name,
		Namespace:    namespace,
		Labels:       make(map[string]string),
		EnvVars:      make(map[string]string),
		Annotations:  make(map[string]string),
		Containers:   make([]Container, 0),
	}

	dependencies := make([]Dependency, 0)
	depSet := make(map[string]bool)

	addDependency := func(to string) {
		to = strings.TrimSpace(to)
		if to == "" || to == name {
			return
		}
		key := name + "->" + to
		if !depSet[key] {
			depSet[key] = true
			dependencies = append(dependencies, Dependency{
				From: name,
				To:   to,
			})
		}
	}

	if obj == nil {
		return dep, dependencies
	}

	metadata, ok := obj["metadata"].(map[string]interface{})
	if ok && metadata != nil {
		if annotations, ok := metadata["annotations"].(map[string]interface{}); ok && annotations != nil {
			for k, v := range annotations {
				dep.Annotations[k] = fmt.Sprintf("%v", v)
			}

			if depStr, ok := annotations["scout/dependencies"].(string); ok {
				for _, depName := range strings.Split(depStr, ",") {
					addDependency(depName)
				}
			}
		}
	}

	spec, ok := obj["spec"].(map[string]interface{})
	if !ok || spec == nil {
		return dep, dependencies
	}

	template, ok := spec["template"].(map[string]interface{})
	if !ok || template == nil {
		return dep, dependencies
	}

	tmplMeta, ok := template["metadata"].(map[string]interface{})
	if ok && tmplMeta != nil {
		if labels, ok := tmplMeta["labels"].(map[string]interface{}); ok && labels != nil {
			for k, v := range labels {
				dep.Labels[k] = fmt.Sprintf("%v", v)
			}
		}
	}

	tmplSpec, ok := template["spec"].(map[string]interface{})
	if !ok || tmplSpec == nil {
		return dep, dependencies
	}

	containers, ok := tmplSpec["containers"].([]interface{})
	if !ok || containers == nil {
		return dep, dependencies
	}

	for _, c := range containers {
		container := parseContainer(c)
		dep.Containers = append(dep.Containers, container)

		for k, v := range container.EnvVars {
			dep.EnvVars[k] = v

			for _, suffix := range []string{"_SERVICE", "_HOST", "_URL", "_ENDPOINT"} {
				if strings.HasSuffix(k, suffix) {
					targetSvc := strings.TrimSuffix(k, suffix)
					targetSvc = strings.ToLower(strings.ReplaceAll(targetSvc, "_", "-"))
					if isInternalService(targetSvc) {
						addDependency(targetSvc)
					}
				}
			}

			if strings.Contains(v, "://") {
				hostPart := extractHost(v)
				if hostPart != "" && isInternalService(hostPart) {
					addDependency(hostPart)
				}
			}
		}
	}

	return dep, dependencies
}

func extractHost(url string) string {
	parts := strings.SplitN(url, "://", 2)
	if len(parts) != 2 {
		return ""
	}
	hostPart := parts[1]
	if slashIdx := strings.Index(hostPart, "/"); slashIdx > 0 {
		hostPart = hostPart[:slashIdx]
	}
	if colonIdx := strings.Index(hostPart, ":"); colonIdx > 0 {
		hostPart = hostPart[:colonIdx]
	}
	return hostPart
}

func isInternalService(host string) bool {
	if host == "" {
		return false
	}
	if strings.Contains(host, ".") {
		return false
	}
	externalNames := map[string]bool{
		"localhost":   true,
		"127.0.0.1":   true,
		"postgres":    false,
		"mysql":       false,
		"mongodb":     false,
	}
	if externalNames[host] {
		return false
	}
	return true
}

func parseContainer(c interface{}) Container {
	container := Container{
		EnvVars: make(map[string]string),
	}

	cm, ok := c.(map[string]interface{})
	if !ok || cm == nil {
		return container
	}

	container.Name = getString(cm, "name")
	container.Image = getString(cm, "image")

	env, ok := cm["env"].([]interface{})
	if !ok || env == nil {
		return container
	}

	for _, e := range env {
		em, ok := e.(map[string]interface{})
		if !ok || em == nil {
			continue
		}
		key := getString(em, "name")
		value := getString(em, "value")
		if key != "" {
			container.EnvVars[key] = value
		}
	}

	return container
}

func getString(m map[string]interface{}, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}
