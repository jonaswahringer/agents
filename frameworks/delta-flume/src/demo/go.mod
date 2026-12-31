module github.com/jonaswahringer/delta-flume/src/demo

go 1.26.12

require (
	github.com/hashicorp/yamux v0.1.2
	github.com/jonaswahringer/delta-flume v0.0.0
)

require go.yaml.in/yaml/v3 v3.0.6 // indirect

replace github.com/jonaswahringer/delta-flume => ../..
