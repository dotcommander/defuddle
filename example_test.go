package defuddle_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/dotcommander/defuddle"
)

func ExampleParseFromString() {
	page, err := os.ReadFile("testdata/example_article.html")
	if err != nil {
		log.Fatal(err)
	}
	article, err := defuddle.ParseFromString(context.Background(), string(page), nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(article.Title)
	// Output: Go release notes
}

func ExampleExtractTables() {
	tables, err := defuddle.ExtractTables(`<table><tr><th>Package</th><th>Version</th></tr>
<tr><td>example.org/mod</td><td>v1.2.0</td></tr></table>`)
	if err != nil {
		log.Fatal(err)
	}
	for _, table := range tables {
		fmt.Println(table.Headers)
		for _, row := range table.Rows {
			fmt.Println(row)
		}
	}
	// Output:
	// [Package Version]
	// [example.org/mod v1.2.0]
}

func ExampleParseFromString_cancellation() {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := defuddle.ParseFromString(ctx, "<article>Release notes</article>", nil)
	fmt.Println(errors.Is(err, context.Canceled))
	// Output: true
}
