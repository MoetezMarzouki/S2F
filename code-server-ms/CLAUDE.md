# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

This is a Kubernetes-based development platform that provides browser-based IDE access (code-server) protected by JWT authentication. Users authenticate via a Go GraphQL service that validates credentials against OpenLDAP, generates JWT tokens, and uses Traefik middleware to secure access to the IDE.

## Architecture

### Components
- **OpenLDAP**: LDAP directory service (port 389) running in `dev-platform` namespace
- **phpLDAPadmin**: Web UI for LDAP management at `ldap.localhost`
- **User Service**: Go application with GraphQL API, LDAP authentication, and JWT generation
- **code-server**: Browser-based VS Code IDE at `ide.localhost`, protected by Traefik JWT middleware
- **Traefik**: Ingress controller with IngressRoutes for routing and JWT middleware

### Authentication Flow
1. User sends GraphQL `login` mutation to user-service with username/password
2. User-service validates credentials against OpenLDAP via LDAP bind
3. On success, generates JWT token with HS256 signing
4. Frontend receives token and redirects to `http://ide.localhost` with `Authorization: Bearer <token>` header
5. Traefik JWT middleware validates token before proxying to code-server
6. User accesses authenticated IDE session

### Technology Stack
- **Backend**: Go 1.21 with `go-ldap/ldap/v3`, `golang-jwt/jwt/v5`, `graphql-go/graphql`
- **LDAP**: OpenLDAP (osixia/openldap:1.5.0)
- **IDE**: code-server (codercom/code-server:latest)
- **Ingress**: Traefik with IngressRoute CRDs and custom middleware
- **Orchestration**: Kubernetes (k3s via Rancher Desktop)
- **Dev Workflow**: Skaffold for local development automation

## Development Commands

### Start the entire platform
```bash
skaffold dev
```
This builds user-service, deploys all k8s manifests, sets up port forwarding, and watches for changes.

### Build user-service locally
```bash
cd user-service
go mod download
go build -o user-service main.go
```

### Run user-service locally (requires LDAP access)
```bash
cd user-service
export LDAP_URL="ldap://openldap.dev-platform.svc.cluster.local:389"
export LDAP_BASE_DN="dc=devplatform,dc=local"
export LDAP_BIND_DN="cn=admin,dc=devplatform,dc=local"
export LDAP_BIND_PASSWORD="admin123"
export JWT_SECRET="super-secret-jwt-key-change-in-production"
go run main.go
```

### Test GraphQL API
```bash
curl -X POST http://auth.localhost/graphql \
  -H "Content-Type: application/json" \
  -d '{"query":"mutation { login(username: \"developer\", password: \"devpass\") { token user { username email } } }"}'
```

### Kubernetes Operations
```bash
# View all resources
kubectl get all -n dev-platform

# Check pod logs
kubectl logs -n dev-platform deployment/user-service -f
kubectl logs -n dev-platform deployment/openldap -f
kubectl logs -n dev-platform deployment/code-server -f

# Restart deployment
kubectl rollout restart deployment/user-service -n dev-platform

# Delete and recreate namespace
kubectl delete namespace dev-platform
kubectl apply -f k8s/

# Port forward manually
kubectl port-forward -n dev-platform svc/user-service 8080:80
```

### Docker Operations
```bash
# Build user-service image
cd user-service
docker build -t user-service:latest .

# For Rancher Desktop, images are built by Skaffold automatically
```

## Code Structure

### user-service/main.go
- `authenticateWithLDAP()`: Connects to OpenLDAP, searches for user by uid, validates password via LDAP bind
- `generateJWT()`: Creates JWT with username, email, 24h expiration using HS256
- `extractUserFromToken()`: Parses and validates JWT from Authorization header
- `setupGraphQL()`: Defines GraphQL schema with `login` mutation and `me` query
- `authMiddleware()`: HTTP middleware that extracts JWT from Bearer token and adds user to context

### GraphQL Schema (user-service/schema.graphql)
- **Mutation**: `login(username, password)` returns `AuthPayload` with token and user
- **Query**: `me` returns current authenticated user (requires JWT in header)

### Kubernetes Manifests
- **k8s/openldap.yaml**: Deployment, Service, PVC, ConfigMap, Secret for LDAP server
- **k8s/phpldapadmin.yaml**: Deployment, Service, IngressRoute for LDAP UI
- **k8s/user-service.yaml**: Deployment, Service, ConfigMap, Secret, IngressRoute for auth API
- **k8s/code-server.yaml**: Deployment, Service, PVC, Middleware (JWT), IngressRoute for IDE

## Important Configuration

### LDAP Connection
- URL: `ldap://openldap.dev-platform.svc.cluster.local:389`
- Base DN: `dc=devplatform,dc=local`
- Admin DN: `cn=admin,dc=devplatform,dc=local`
- Admin Password: `admin123` (stored in k8s/openldap.yaml Secret)

### JWT Configuration
- Secret: `super-secret-jwt-key-change-in-production` (stored in k8s/user-service.yaml Secret)
- Algorithm: HS256
- Expiration: 24 hours
- Claims: username, email, standard JWT claims (exp, iat, iss)

### Traefik JWT Middleware
Located in k8s/code-server.yaml:
- Middleware name: `jwt-auth`
- Plugin: `jwtAuth` (requires Traefik plugin installation)
- Secret: Base64-encoded JWT secret (must match user-service JWT_SECRET)
- Header: `Authorization` with `Bearer ` prefix

**CRITICAL**: The base64 secret in code-server.yaml JWT middleware MUST match the JWT_SECRET in user-service. Update both when changing secrets.

### Ingress Routes
- `ldap.localhost` → phpldapadmin:80 (no auth)
- `auth.localhost` → user-service:80 (no auth, handles login)
- `ide.localhost` → code-server:80 (protected by jwt-auth middleware)

## Development Workflow

### Adding new GraphQL fields
1. Update `user-service/schema.graphql`
2. Modify GraphQL types/fields in `setupGraphQL()` function in main.go
3. Implement resolver logic
4. Skaffold will auto-rebuild and redeploy

### Changing LDAP schema or users
1. Access phpLDAPadmin at http://ldap.localhost
2. Login with admin credentials
3. Modify directory entries
4. Changes persist in PVC (`openldap-pvc`)

### Updating JWT logic
1. Modify `generateJWT()` or `extractUserFromToken()` in user-service/main.go
2. Update Claims struct if adding new claims
3. Test with GraphQL mutation
4. Ensure Traefik middleware remains compatible

### Testing authentication flow
1. Create LDAP user via phpLDAPadmin (uid=testuser)
2. Execute login mutation: `mutation { login(username: "testuser", password: "pass") { token } }`
3. Copy token from response
4. Use browser extension (e.g., ModHeader) to add `Authorization: Bearer <token>` header
5. Navigate to http://ide.localhost
6. Should see code-server IDE

## Common Issues

### "user not found" from GraphQL
- Check LDAP user exists: access phpLDAPadmin
- Verify user has `uid` attribute matching username
- Confirm user is under correct base DN

### JWT validation fails at Traefik
- Ensure JWT_SECRET matches between user-service and code-server middleware
- Verify base64 encoding in code-server.yaml middleware
- Check Traefik logs: `kubectl logs -n kube-system deployment/traefik`

### code-server shows 401/403
- Verify JWT token is valid (not expired)
- Check Authorization header format: `Bearer <token>` (note the space)
- Confirm jwt-auth middleware is applied in IngressRoute

### LDAP connection errors
- Check OpenLDAP pod is running: `kubectl get pods -n dev-platform`
- Verify service DNS: `kubectl exec -n dev-platform deployment/user-service -- nslookup openldap`
- Check LDAP logs: `kubectl logs -n dev-platform deployment/openldap`

### Skaffold build failures
- Ensure Go modules are valid: `cd user-service && go mod tidy`
- Check Dockerfile syntax
- Verify Docker daemon is running in Rancher Desktop

## File Locations

- All Kubernetes manifests: `k8s/*.yaml`
- User service source: `user-service/main.go`
- GraphQL schema: `user-service/schema.graphql`
- Go dependencies: `user-service/go.mod`
- Dockerfile: `user-service/Dockerfile`
- Skaffold config: `skaffold.yaml` (root)

## Security Considerations

- Default passwords are for local development only - NEVER use in production
- JWT secret should be rotated regularly and stored in proper secret management
- LDAP TLS is disabled for local dev - enable for production (`LDAP_TLS=true`)
- Traefik should use HTTPS/TLS certificates in production
- Consider implementing JWT refresh tokens for longer sessions
- Add rate limiting to GraphQL endpoint to prevent brute force attacks
