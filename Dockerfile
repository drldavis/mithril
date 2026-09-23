FROM node:24-alpine AS frontend
WORKDIR /src/web
ARG VITE_CLERK_PUBLISHABLE_KEY
ENV VITE_CLERK_PUBLISHABLE_KEY=${VITE_CLERK_PUBLISHABLE_KEY}
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.25.11-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mithril ./cmd/mithril \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S mithril \
    && adduser -S -G mithril mithril
WORKDIR /app
COPY --from=backend /out/mithril ./mithril
COPY --from=backend /out/migrate ./migrate
COPY --from=frontend /src/web/dist ./web/dist
COPY db/migrations ./db/migrations
ENV MIGRATIONS_DIR=/app/db/migrations
ENV STATIC_DIR=/app/web/dist
EXPOSE 8080
USER mithril
CMD ["./mithril"]
