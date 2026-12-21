export const SAMPLE_COMPOSE = `services:
  app:
    image: ghcr.io/gettako/tako-api:v1.2.0
    restart: unless-stopped
    ports:
      - "8080:8080"
      - "50051:50051"
    environment:
      - NODE_ENV=production
      - GRPC_PORT=50051
      - DATABASE_URL=postgres://tako:secret@db:5432/takodb
`

// Compose template presets for multi-container deployments
export const COMPOSE_TEMPLATES = [
  {
    id: "web-redis",
    title: "Web App + Redis Cache",
    description: "Frontend HTTP service paired with an in-memory Redis layer",
    content: `services:
  web:
    image: ghcr.io/gettako/sample-web:v1.0.0
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - REDIS_URL=redis://cache:6379
    depends_on:
      - cache

  cache:
    image: redis:7.2-alpine
    restart: unless-stopped
    command: redis-server --save 60 1 --loglevel warning
`,
  },
  {
    id: "api-postgres",
    title: "REST API + PostgreSQL",
    description: "Database-backed API service with automated schema migrations",
    content: `services:
  api:
    image: ghcr.io/gettako/sample-api:v2.1.0
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - DATABASE_URL=postgres://tako:takosecret@db:5432/production
    depends_on:
      - db

  db:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      - POSTGRES_USER=tako
      - POSTGRES_PASSWORD=takosecret
      - POSTGRES_DB=production
    volumes:
      - pgdata:/var/lib/postgresql/data

volumes:
  pgdata:
`,
  },
  {
    id: "microservices",
    title: "Microservices Stack",
    description: "API gateway, background worker, message broker and cache",
    content: SAMPLE_COMPOSE,
  },
]
