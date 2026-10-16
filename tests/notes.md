internal/
├── domain/
│   ├── document.go
│   ├── page.go
│   ├── person.go
│   ├── place.go
│   ├── user.go
│   ├── processing_job.go
│   └── artifact.go
│
├── service/
│   ├── document.go
│   ├── processing.go
│   ├── person.go
│   └── search.go
│
├── repository/
│   ├── document.go
│   ├── processing_job.go
│   └── postgres/
│       ├── document.go
│       └── processing_job.go
│
├── http/
│   ├── router.go
│   ├── middleware/
│   └── handler/
│       ├── document.go
│       ├── processing.go
│       └── user.go
│
├── processing/
│   ├── dispatcher.go
│   ├── transcription.go
│   ├── conversion.go
│   └── client.go
│
├── storage/
│   └── s3.go
│
└── config/
    └── config.go







    archive/
├── backend/
│   ├── cmd/
│   │   ├── server/
│   │   │   └── main.go
│   │   └── dispatcher/
│   │       └── main.go
│   │
│   ├── internal/
│   │   ├── domain/
│   │   ├── service/
│   │   ├── repository/
│   │   ├── http/
│   │   ├── queue/
│   │   ├── processor/
│   │   ├── storage/
│   │   └── config/
│   │
│   └── go.mod
│
├── processor/
│   ├── Dockerfile
│   ├── pyproject.toml
│   └── archive_processor/
│       ├── api/
│       ├── transcription/
│       ├── conversion/
│       └── preprocessing/
│
├── frontend/
│   └── ...
│
├── migrations/
├── docs/
├── docker-compose.yml
└── README.md