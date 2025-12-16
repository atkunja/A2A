# Protocol Buffer Setup

The Go services require generated protocol buffer code. Here's how to set it up:

## Install Protocol Buffer Compiler

### macOS
```bash
brew install protobuf
```

### Linux
```bash
# Ubuntu/Debian
sudo apt-get install protobuf-compiler

# Or download from: https://github.com/protocolbuffers/protobuf/releases
```

### Windows
Download from: https://github.com/protocolbuffers/protobuf/releases

## Install Go Plugins

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

## Generate Code

```bash
make proto
```

Or manually:

```bash
protoc --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/*.proto
```

## Verify

After generation, you should see Go files in `proto/` directory (or a `proto/gen/` directory depending on your setup).

## Note

The proto files are in `proto/` but the generated Go code needs to be accessible. You may need to adjust the import paths in the service files or set up the proto directory structure to match your Go module structure.

