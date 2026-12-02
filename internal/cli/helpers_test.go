package cli

import "github.com/k1tesurfen/skuld/internal/notion"

func blk(typ, text string) notion.Block {
	return notion.Block{Type: typ, Content: notion.BlockContent{RichText: []notion.RichText{{Type: "text", PlainText: text}}}}
}
