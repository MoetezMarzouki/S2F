package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/graphql-go/graphql"
	"github.com/graphql-go/handler"
	"github.com/rs/cors"
)

var (
	jwtSecret     = []byte(getEnv("JWT_SECRET", "your-secret-key-change-in-production"))
	ldapURL       = getEnv("LDAP_URL", "ldap://openldap.dev-platform.svc.cluster.local:389")
	ldapBaseDN    = getEnv("LDAP_BASE_DN", "dc=devplatform,dc=local")
	ldapBindDN    = getEnv("LDAP_BIND_DN", "cn=admin,dc=devplatform,dc=local")
	ldapBindPwd   = getEnv("LDAP_BIND_PASSWORD", "admin123")
)

type User struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

type AuthPayload struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

type Claims struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	jwt.RegisteredClaims
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func authenticateWithLDAP(username, password string) (*User, error) {
	l, err := ldap.DialURL(ldapURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to LDAP: %w", err)
	}
	defer l.Close()

	// First bind with admin credentials
	err = l.Bind(ldapBindDN, ldapBindPwd)
	if err != nil {
		return nil, fmt.Errorf("failed to bind with admin: %w", err)
	}

	// Search for the user
	searchRequest := ldap.NewSearchRequest(
		ldapBaseDN,
		ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
		fmt.Sprintf("(&(objectClass=inetOrgPerson)(uid=%s))", username),
		[]string{"dn", "cn", "mail", "uid"},
		nil,
	)

	sr, err := l.Search(searchRequest)
	if err != nil {
		return nil, fmt.Errorf("failed to search for user: %w", err)
	}

	if len(sr.Entries) == 0 {
		return nil, fmt.Errorf("user not found")
	}

	userDN := sr.Entries[0].DN
	cn := sr.Entries[0].GetAttributeValue("cn")
	mail := sr.Entries[0].GetAttributeValue("mail")

	// Try to bind as the user to verify password
	err = l.Bind(userDN, password)
	if err != nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	return &User{
		Username:    username,
		Email:       mail,
		DisplayName: cn,
	}, nil
}

func generateJWT(user *User) (string, error) {
	claims := Claims{
		Username: user.Username,
		Email:    user.Email,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "user-service",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

func extractUserFromToken(tokenString string) (*User, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		return jwtSecret, nil
	})

	if err != nil {
		return nil, err
	}

	if claims, ok := token.Claims.(*Claims); ok && token.Valid {
		return &User{
			Username:    claims.Username,
			Email:       claims.Email,
			DisplayName: claims.Username,
		}, nil
	}

	return nil, fmt.Errorf("invalid token")
}

func setupGraphQL() *graphql.Schema {
	userType := graphql.NewObject(graphql.ObjectConfig{
		Name: "User",
		Fields: graphql.Fields{
			"username": &graphql.Field{
				Type: graphql.String,
			},
			"email": &graphql.Field{
				Type: graphql.String,
			},
			"displayName": &graphql.Field{
				Type: graphql.String,
			},
		},
	})

	authPayloadType := graphql.NewObject(graphql.ObjectConfig{
		Name: "AuthPayload",
		Fields: graphql.Fields{
			"token": &graphql.Field{
				Type: graphql.String,
			},
			"user": &graphql.Field{
				Type: userType,
			},
		},
	})

	rootQuery := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"me": &graphql.Field{
				Type: userType,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					ctx := p.Context
					user, ok := ctx.Value("user").(*User)
					if !ok {
						return nil, fmt.Errorf("unauthorized")
					}
					return user, nil
				},
			},
		},
	})

	rootMutation := graphql.NewObject(graphql.ObjectConfig{
		Name: "Mutation",
		Fields: graphql.Fields{
			"login": &graphql.Field{
				Type: authPayloadType,
				Args: graphql.FieldConfigArgument{
					"username": &graphql.ArgumentConfig{
						Type: graphql.NewNonNull(graphql.String),
					},
					"password": &graphql.ArgumentConfig{
						Type: graphql.NewNonNull(graphql.String),
					},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					username := p.Args["username"].(string)
					password := p.Args["password"].(string)

					user, err := authenticateWithLDAP(username, password)
					if err != nil {
						return nil, err
					}

					token, err := generateJWT(user)
					if err != nil {
						return nil, err
					}

					return AuthPayload{
						Token: token,
						User:  *user,
					}, nil
				},
			},
		},
	})

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    rootQuery,
		Mutation: rootMutation,
	})

	if err != nil {
		log.Fatalf("Failed to create GraphQL schema: %v", err)
	}

	return &schema
}

func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				user, err := extractUserFromToken(parts[1])
				if err == nil {
					ctx := context.WithValue(r.Context(), "user", user)
					r = r.WithContext(ctx)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "healthy"})
}

func main() {
	schema := setupGraphQL()

	h := handler.New(&handler.Config{
		Schema:   schema,
		Pretty:   true,
		GraphiQL: true,
	})

	mux := http.NewServeMux()
	mux.Handle("/graphql", authMiddleware(h))
	mux.HandleFunc("/health", healthHandler)

	corsHandler := cors.New(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
	}).Handler(mux)

	port := getEnv("PORT", "8080")
	log.Printf("User service starting on port %s", port)
	log.Printf("GraphQL endpoint: http://localhost:%s/graphql", port)
	log.Fatal(http.ListenAndServe(":"+port, corsHandler))
}
