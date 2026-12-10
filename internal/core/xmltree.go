package core

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

type xmlPart struct {
	text    string
	child   *xmlNode
	comment string
}

type xmlNode struct {
	Name  xml.Name
	Attrs []xml.Attr
	Parts []xmlPart
}

func parseXML(text string) (*xmlNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	var root *xmlNode
	stack := []*xmlNode{}
	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			node := &xmlNode{Name: value.Name, Attrs: append([]xml.Attr(nil), value.Attr...)}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Parts = append(parent.Parts, xmlPart{child: node})
			} else if root == nil {
				root = node
			} else {
				return nil, fmt.Errorf("XML 存在多个根节点")
			}
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, fmt.Errorf("XML 结束标签 %s 没有对应开始标签", value.Name.Local)
			}
			current := stack[len(stack)-1]
			if current.Name != value.Name {
				return nil, fmt.Errorf("XML 结束标签 %s 与开始标签 %s 不匹配", value.Name.Local, current.Name.Local)
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Parts = append(parent.Parts, xmlPart{text: string([]byte(value))})
			}
		case xml.Comment:
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Parts = append(parent.Parts, xmlPart{comment: string([]byte(value))})
			}
		}
	}
	if root == nil {
		return nil, fmt.Errorf("XML 没有根节点")
	}
	if len(stack) > 0 {
		return nil, fmt.Errorf("XML 开始标签 %s 未闭合", stack[len(stack)-1].Name.Local)
	}
	return root, nil
}

func (n *xmlNode) clone() *xmlNode {
	if n == nil {
		return nil
	}
	result := &xmlNode{Name: n.Name, Attrs: append([]xml.Attr(nil), n.Attrs...)}
	for _, part := range n.Parts {
		part.child = part.child.clone()
		result.Parts = append(result.Parts, part)
	}
	return result
}

func (n *xmlNode) Children(tag string) []*xmlNode {
	var result []*xmlNode
	for _, part := range n.Parts {
		if part.child != nil && (tag == "" || part.child.Name.Local == tag) {
			result = append(result, part.child)
		}
	}
	return result
}

func (n *xmlNode) Child(tag string) *xmlNode {
	for _, part := range n.Parts {
		if part.child != nil && part.child.Name.Local == tag {
			return part.child
		}
	}
	return nil
}

func (n *xmlNode) ChildPath(tags ...string) *xmlNode {
	current := n
	for _, tag := range tags {
		if current == nil {
			return nil
		}
		current = current.Child(tag)
	}
	return current
}

func (n *xmlNode) EnsureChild(tag string) *xmlNode {
	if child := n.Child(tag); child != nil {
		return child
	}
	child := &xmlNode{Name: xml.Name{Local: tag}}
	n.Parts = append(n.Parts, xmlPart{child: child})
	return child
}

func (n *xmlNode) Text() string {
	var result strings.Builder
	for _, part := range n.Parts {
		if part.child == nil && part.comment == "" {
			result.WriteString(part.text)
		}
	}
	return result.String()
}

func (n *xmlNode) ChildText(tag string) string {
	if child := n.Child(tag); child != nil {
		return strings.TrimSpace(child.Text())
	}
	return ""
}

func (n *xmlNode) SetText(value string) {
	if value == "" {
		n.Parts = nil
		return
	}
	n.Parts = []xmlPart{{text: value}}
}

func (n *xmlNode) SetChildText(tag, value string) *xmlNode {
	child := n.EnsureChild(tag)
	child.SetText(value)
	return child
}

func (n *xmlNode) Attr(name string) string {
	for _, attr := range n.Attrs {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

func (n *xmlNode) SetAttr(name, value string) {
	for index, attr := range n.Attrs {
		if attr.Name.Local == name {
			n.Attrs[index].Value = value
			return
		}
	}
	n.Attrs = append(n.Attrs, xml.Attr{Name: xml.Name{Local: name}, Value: value})
}

func (n *xmlNode) RemoveAttr(name string) {
	attrs := n.Attrs[:0]
	for _, attr := range n.Attrs {
		if attr.Name.Local != name {
			attrs = append(attrs, attr)
		}
	}
	n.Attrs = attrs
}

func (n *xmlNode) RemoveChildren(tags ...string) {
	allowed := make(map[string]bool, len(tags))
	for _, tag := range tags {
		allowed[tag] = true
	}
	parts := n.Parts[:0]
	for _, part := range n.Parts {
		if part.child == nil || !allowed[part.child.Name.Local] {
			parts = append(parts, part)
		}
	}
	n.Parts = parts
}

func (n *xmlNode) Append(child *xmlNode) {
	n.Parts = append(n.Parts, xmlPart{child: child})
}

func (n *xmlNode) Serialize() string {
	var buffer bytes.Buffer
	buffer.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	buffer.WriteByte('\n')
	n.writeXML(&buffer, 0)
	buffer.WriteByte('\n')
	return buffer.String()
}

func qualifiedXMLName(name xml.Name) string {
	if name.Space != "" {
		return name.Space + ":" + name.Local
	}
	return name.Local
}

func (n *xmlNode) writeXML(buffer *bytes.Buffer, depth int) {
	indent := strings.Repeat("  ", depth)
	buffer.WriteString(indent)
	buffer.WriteByte('<')
	buffer.WriteString(qualifiedXMLName(n.Name))
	for _, attr := range n.Attrs {
		buffer.WriteByte(' ')
		buffer.WriteString(qualifiedXMLName(attr.Name))
		buffer.WriteString(`="`)
		_ = xml.EscapeText(buffer, []byte(attr.Value))
		buffer.WriteByte('"')
	}
	if len(n.Parts) == 0 {
		buffer.WriteString(" />")
		return
	}
	buffer.WriteByte('>')
	children := n.Children("")
	if len(children) == 0 {
		for _, part := range n.Parts {
			writeXMLPart(buffer, part, depth+1, false)
		}
	} else {
		for _, part := range n.Parts {
			if part.child == nil && part.comment == "" && strings.TrimSpace(part.text) == "" {
				continue
			}
			buffer.WriteByte('\n')
			writeXMLPart(buffer, part, depth+1, true)
		}
		buffer.WriteByte('\n')
		buffer.WriteString(indent)
	}
	buffer.WriteString("</")
	buffer.WriteString(qualifiedXMLName(n.Name))
	buffer.WriteByte('>')
}

func writeXMLPart(buffer *bytes.Buffer, part xmlPart, depth int, indented bool) {
	if part.child != nil {
		part.child.writeXML(buffer, depth)
		return
	}
	if part.comment != "" {
		if indented {
			buffer.WriteString(strings.Repeat("  ", depth))
		}
		buffer.WriteString("<!--")
		buffer.WriteString(part.comment)
		buffer.WriteString("-->")
		return
	}
	buffer.WriteString(escapeXMLText(part.text))
}

func escapeXMLText(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return replacer.Replace(value)
}
