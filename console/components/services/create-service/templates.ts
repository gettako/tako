// The web containers are placeholders that answer on port 8080; users put their own image there.
export const COMPOSE_TEMPLATES = [
  {
    id: "web-redis",
    title: "Web App + Redis Cache",
    description: "A placeholder web container and a Redis cache",
    passwords: [] as string[],
    content: `services:
  web:
    image: traefik/whoami:v1.11
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - WHOAMI_PORT_NUMBER=8080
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
    description: "A placeholder API container and a PostgreSQL 16 database",
    // Generated for each new service and kept in its environment variables.
    passwords: ["POSTGRES_PASSWORD"],
    content: `services:
  api:
    image: traefik/whoami:v1.11
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - WHOAMI_PORT_NUMBER=8080
      - DATABASE_URL=postgres://tako:\${POSTGRES_PASSWORD}@db:5432/production
    depends_on:
      - db

  db:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      - POSTGRES_USER=tako
      - POSTGRES_PASSWORD=\${POSTGRES_PASSWORD}
      - POSTGRES_DB=production
    volumes:
      - pgdata:/var/lib/postgresql/data

volumes:
  pgdata:
`,
  },
]
