# Cloudspace

Cloudspace is a cloud-based file storage and sharing application developed as a group project for DAT515 – Cloud Computing at the University of Stavanger.

The application allows authenticated users to upload, manage, download and share files through a web interface.

## Application Screenshots

### Login Page

The Cloudspace login page, supporting local authentication and Keycloak.

![Cloudspace Login](screenshots/login.png)

### File Dashboard

The main dashboard displaying uploaded files, storage usage and file management options.

![File Dashboard](screenshots/dashboard.png)

### File Sharing

Users can share files with other registered Cloudspace users.

![File Sharing](screenshots/sharing.png)

### Shared with Me

A separate view showing files shared with the logged-in user.

![Shared with Me](screenshots/shared-with-me.png)

### Keycloak Authentication

External authentication using Keycloak and OpenID Connect (OIDC).

![Keycloak Login](screenshots/keycloak-login.png)

## Features

- User authentication with Keycloak and OpenID Connect (OIDC).
- File upload, listing and download.
- File sharing between registered users.
- Separate views for files shared with you and files shared by you.
- Permission revocation by the file owner.
- PostgreSQL for user data, file metadata and sharing permissions.
- OpenStack Swift for file storage.

## Architecture

- **Frontend:** HTML, CSS and JavaScript.
- **Backend:** Go REST API.
- **Authentication:** Keycloak with OpenID Connect.
- **Database:** PostgreSQL.
- **Object storage:** OpenStack Swift.
- **Containerization:** Docker.
- **Orchestration:** Kubernetes.
- **CI:** GitHub Actions for automated testing and Docker image publishing.

The Go application serves both the frontend and backend API. PostgreSQL stores application metadata and access permissions, while OpenStack Swift stores the actual file contents.

## Repository Structure

```text
.
├── cmd/                  # Application entry point
├── frontend/             # Web interface and frontend tests
├── internal/             # Backend application logic
├── kubernetes/           # Kubernetes manifests
├── screenshots/          # Application screenshots
├── Dockerfile
├── docker-compose.yml
├── go.mod
└── README.md
```

## Getting Started

### Prerequisites

- Go
- Docker
- Node.js and npm
- PostgreSQL
- OpenStack Swift access for full storage functionality
- Keycloak configuration for OIDC authentication

### Build the backend

```bash
go build ./...
```

### Build the Docker image

```bash
docker build -t cloudspace:local .
```

### Install frontend dependencies

```bash
cd frontend
npm ci
```

The application requires environment-specific configuration for PostgreSQL, Swift and Keycloak. Credentials and secrets must be supplied securely and must not be committed to the repository.

## Testing

Backend tests:

```bash
go test ./...
```

Frontend tests:

```bash
cd frontend
npm ci
npm test
```

GitHub Actions is used to automate testing and Docker image publishing.

## Deployment

Cloudspace was deployed as part of the DAT515 course project in a Kubernetes environment at the University of Stavanger.

Kubernetes manifests are included in the `kubernetes/` directory. The deployment depends on external infrastructure, including persistent database storage, OpenStack Swift and configured authentication services.

The original course deployment is not presented as a currently available public service.

## Project Context

Cloudspace was developed collaboratively as a group project. This repository presents the project and its technical implementation as part of a personal portfolio.

- **Course:** DAT515 – Cloud Computing
- **Institution:** University of Stavanger
- **Project:** Group 10
- **Year:** 2026
