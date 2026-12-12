module github.com/howarddierking/event-model-binding-axon

go 1.27.4

require github.com/howarddierking/event-model-cli v0.0.0

require gopkg.in/yaml.v3 v3.0.1 // indirect

// Until event-model-cli is published, build against the checkout beside this one.
replace github.com/howarddierking/event-model-cli => ../event-model-cli
