package main

import (
	"fmt"
	"io"

	"github.com/Mohan99633/TinyDot/internal/artifact"
)

func pullReporter(out io.Writer) func(artifact.PullProgress) {
	lastPercent := int64(-1)
	return func(progress artifact.PullProgress) {
		switch progress.Stage {
		case artifact.PullDownloading:
			percent := progress.Received * 100 / progress.Total
			if lastPercent < 0 && progress.Received > 0 {
				fmt.Fprintf(out, "Resuming at %d / %d bytes (%d%%)\n", progress.Received, progress.Total, percent)
			} else if lastPercent < 0 || percent/5 > lastPercent/5 {
				fmt.Fprintf(out, "Downloading %d / %d bytes (%d%%)\n", progress.Received, progress.Total, percent)
			}
			lastPercent = percent
		case artifact.PullVerifying:
			fmt.Fprintln(out, "Verifying artifact SHA-256")
		case artifact.PullCached:
			fmt.Fprintln(out, "Using verified cached artifact")
		}
	}
}
