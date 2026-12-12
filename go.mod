module github.com/gravixlayer/gravixlayer-go

go 1.25

toolchain go1.26.12

// v0.2.0 was accidentally tagged with a minor bump; its content is
// identical to v0.1.1. v0.2.1 exists only to carry this retraction.
retract (
	v0.2.0
	v0.2.1
)
