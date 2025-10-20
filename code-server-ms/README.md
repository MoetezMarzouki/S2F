# Kubernetes Development Platform

A complete local development platform running on Kubernetes with LDAP authentication, JWT authorization, and browser-based IDE access.

## Architecture

This platform consists of:

- **OpenLDAP**: User directory service for centralized authentication
- **phpLDAPadmin**: Web UI for managing LDAP users and groups
- **User Service**: Go-based GraphQL API with LDAP authentication and JWT generation
- **code-server**: VS Code in the browser, protected by JWT middleware
- **Traefik**: Ingress controller with JWT middleware for secure access

## Prerequisites

1. **Rancher Desktop** with k3s enabled
2. **Skaffold** for local development workflow
3. **kubectl** for Kubernetes management
4. **Traefik** installed as ingress controller

### Install Traefik in Rancher Desktop

```bash
# Add Traefik Helm repository
helm repo add traefik https://traefik.github.io/charts
helm repo update

# Install Traefik
helm install traefik traefik/traefik -n kube-system
```

## Quick Start

1. **Start the platform**:
```bash
skaffold dev
```

This will:
- Build the user-service Docker image
- Deploy all Kubernetes manifests
- Set up port forwarding
- Watch for file changes and auto-rebuild

2. **Access the services**:

- phpLDAPadmin: http://ldap.localhost
- User Service GraphQL: http://auth.localhost/graphql
- Code Server IDE: http://ide.localhost (requires JWT token)

## User Flow

### 1. Create LDAP Users

Access phpLDAPadmin at http://ldap.localhost

- Login DN: `cn=admin,dc=devplatform,dc=local`
- Password: `admin123`

Create a user:
- Navigate to `dc=devplatform,dc=local`
- Create new entry → Generic: User Account
- Username: `developer`
- Password: `devpass`
- Email: `dev@devplatform.local`

### 2. Login via GraphQL

Open http://auth.localhost/graphql and execute:

```graphql
mutation {
  login(username: "developer", password: "devpass") {
    token
    user {
      username
      email
      displayName
    }
  }
}
```

Copy the returned JWT token.

### 3. Access Code Server

Option A - Browser with extension:
1. Install a browser extension like "ModHeader"
2. Add header: `Authorization: Bearer <your-jwt-token>`
3. Navigate to http://ide.localhost

Option B - cURL test:
```bash
curl -H "Authorization: Bearer <your-jwt-token>" http://ide.localhost
```

## Development

### User Service

The Go-based authentication service:

```bash
cd user-service

# Run locally (requires LDAP connection)
go run main.go

# Build Docker image manually
docker build -t user-service:latest .

# Run tests
go test ./...
```

### Modify Kubernetes Manifests

All manifests are in the `k8s/` directory:

- `openldap.yaml` - LDAP server configuration
- `phpldapadmin.yaml` - LDAP management UI
- `user-service.yaml` - Authentication service
- `code-server.yaml` - IDE with JWT middleware

After editing, Skaffold will automatically redeploy.

### Configuration

#### LDAP Settings

Edit `k8s/openldap.yaml`:
```yaml
data:
  LDAP_ORGANISATION: "YourOrg"
  LDAP_DOMAIN: "yourorg.local"
```

#### JWT Secret

Edit `k8s/user-service.yaml` and `k8s/code-server.yaml`:
```yaml
stringData:
  JWT_SECRET: "your-new-secret-key"
```

**Important**: The JWT secret in code-server.yaml must be base64 encoded:
```bash
echo -n "your-new-secret-key" | base64
```

## Troubleshooting

### Check pod status
```bash
kubectl get pods -n dev-platform
```

### View logs
```bash
kubectl logs -n dev-platform deployment/user-service
kubectl logs -n dev-platform deployment/openldap
kubectl logs -n dev-platform deployment/code-server
```

### Test LDAP connectivity
```bash
kubectl exec -n dev-platform deployment/user-service -- nc -zv openldap 389
```

### Restart deployments
```bash
kubectl rollout restart deployment/user-service -n dev-platform
```

## Security Notes

1. **Change default passwords** in production
2. **Use TLS/SSL** for LDAP (currently disabled for local dev)
3. **Rotate JWT secrets** regularly
4. **Use proper RBAC** for Kubernetes access
5. **Enable Traefik TLS** for HTTPS

## Port Forwarding

Skaffold automatically forwards these ports:

- 8081 → phpLDAPadmin (80)
- 8082 → user-service (80)
- 8083 → code-server (80)

Access via:
- http://localhost:8081 (phpLDAPadmin)
- http://localhost:8082/graphql (User Service)
- http://localhost:8083 (Code Server - requires JWT)

## Clean Up

Stop Skaffold with `Ctrl+C`, then:

```bash
kubectl delete namespace dev-platform
```

## Project Structure

```
.
├── k8s/
│   ├── openldap.yaml           # LDAP server
│   ├── phpldapadmin.yaml       # LDAP UI
│   ├── user-service.yaml       # Auth service + IngressRoute
│   └── code-server.yaml        # IDE + JWT middleware
├── user-service/
│   ├── main.go                 # Go application
│   ├── schema.graphql          # GraphQL schema
│   ├── Dockerfile              # Container image
│   └── go.mod                  # Go dependencies
├── skaffold.yaml               # Dev workflow automation
└── README.md
```

## Next Steps

- Add more GraphQL mutations (user registration, password reset)
- Implement LDAP groups for role-based access control
- Add metrics and monitoring (Prometheus/Grafana)
- Set up CI/CD pipeline
- Add TLS certificates for production
