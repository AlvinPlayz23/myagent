const std = @import("std");
const Allocator = std.mem.Allocator;

pub const Span = struct {
    start: usize,
    end: usize,
};

pub const Diagnostic = struct {
    span: Span,
    message: []const u8,
};

pub const Tag = enum {
    div,
    p,
    span,
    button,
};

pub const Part = union(enum) {
    literal: Span,
    binding: Span,
};

pub const Element = struct {
    tag: Tag,
    span: Span,
    parent: ?usize,
    id: ?Span = null,
    class: ?Span = null,
    click: ?Span = null,
    disabled: ?Span = null,
    parts: []const Part = &.{},
};

pub const Document = struct {
    elements: []const Element,
    allocator: Allocator,

    pub fn deinit(self: *Document) void {
        for (self.elements) |element| {
            if (element.parts.len != 0) self.allocator.free(element.parts);
        }
        if (self.elements.len != 0) self.allocator.free(self.elements);
        self.elements = &.{};
    }
};

const max_nesting = 128;

pub fn parse(allocator: Allocator, source: []const u8, diagnostic: *?Diagnostic) !Document {
    var parser = Parser{ .allocator = allocator, .source = source, .diagnostic = diagnostic };
    errdefer parser.deinit();
    try parser.parseRoot();
    const elements = try parser.elements.toOwnedSlice(allocator);
    return .{ .elements = elements, .allocator = allocator };
}

/// Uses caller-provided typed comptime buffers without allocating.
pub fn parseInto(source: []const u8, diagnostic: *?Diagnostic, elements: []Element, parts: []Part) ![]const Element {
    if (!@inComptime()) @compileError("parseInto is comptime-only");
    var parser = Parser{
        .allocator = undefined,
        .source = source,
        .diagnostic = diagnostic,
        .elements = .initBuffer(elements),
        .static_parts = .initBuffer(parts),
    };
    try parser.parseRoot();
    return parser.elements.items;
}

const Parser = struct {
    allocator: Allocator,
    source: []const u8,
    diagnostic: *?Diagnostic,
    pos: usize = 0,
    elements: std.ArrayList(Element) = .empty,
    static_parts: std.ArrayList(Part) = .empty,

    fn parseRoot(self: *Parser) !void {
        self.diagnostic.* = null;
        if (invalidUtf8(self.source)) |bad_span| return self.fail(bad_span, "markup is not valid UTF-8");

        try self.skipWhitespaceAndComments();
        if (self.pos == self.source.len) return self.fail(.{ .start = self.pos, .end = self.pos }, "expected one root element");
        if (self.source[self.pos] != '<' or self.startsWith("</"))
            return self.fail(self.pointSpan(), "expected a root element");

        _ = try self.parseElement(null, 1);
        try self.skipWhitespaceAndComments();
        if (self.pos != self.source.len) return self.fail(self.pointSpan(), "expected exactly one root element");
    }

    fn append(self: *Parser, list: anytype, item: std.meta.Elem(@TypeOf(list.items))) !void {
        if (@inComptime()) {
            try list.appendBounded(item);
        } else {
            try list.append(self.allocator, item);
        }
    }

    fn deinit(self: *Parser) void {
        for (self.elements.items) |element| {
            if (element.parts.len != 0) self.allocator.free(element.parts);
        }
        self.elements.deinit(self.allocator);
    }

    fn fail(self: *Parser, span: Span, message: []const u8) error{InvalidMarkup} {
        if (self.diagnostic.* == null) self.diagnostic.* = .{ .span = span, .message = message };
        return error.InvalidMarkup;
    }

    fn pointSpan(self: *const Parser) Span {
        return .{ .start = self.pos, .end = @min(self.pos + 1, self.source.len) };
    }

    fn startsWith(self: *const Parser, text: []const u8) bool {
        return std.mem.startsWith(u8, self.source[self.pos..], text);
    }

    fn skipWhitespace(self: *Parser) void {
        while (self.pos < self.source.len and isWhitespace(self.source[self.pos])) : (self.pos += 1) {}
    }

    fn skipWhitespaceAndComments(self: *Parser) !void {
        while (true) {
            self.skipWhitespace();
            if (!self.startsWith("<!--")) return;
            try self.consumeComment();
        }
    }

    fn consumeComment(self: *Parser) !void {
        const start = self.pos;
        const body_start = start + "<!--".len;
        const close = std.mem.indexOfPos(u8, self.source, body_start, "-->") orelse
            return self.fail(.{ .start = start, .end = self.source.len }, "unterminated HTML comment");
        self.pos = close + "-->".len;
    }

    fn parseElement(self: *Parser, parent: ?usize, depth: usize) anyerror!usize {
        if (depth > max_nesting) {
            return self.fail(.{ .start = self.pos, .end = @min(self.pos + 1, self.source.len) }, "maximum element nesting exceeded");
        }

        const element_start = self.pos;
        if (self.pos >= self.source.len or self.source[self.pos] != '<' or self.startsWith("</")) {
            return self.fail(self.pointSpan(), "expected an opening tag");
        }
        self.pos += 1;
        const name_start = self.pos;
        while (self.pos < self.source.len and isNameByte(self.source[self.pos])) : (self.pos += 1) {}
        if (self.pos == name_start) return self.fail(self.pointSpan(), "expected a tag name");
        const tag_name = self.source[name_start..self.pos];
        const tag = tagFromName(tag_name) orelse return self.fail(.{ .start = name_start, .end = self.pos }, "unknown tag");

        var id: ?Span = null;
        var class: ?Span = null;
        var click: ?Span = null;
        var disabled: ?Span = null;
        var saw_id = false;
        var saw_class = false;
        var saw_click = false;
        var saw_disabled = false;
        var self_closing = false;
        var previous_attribute = false;
        var opening_end: usize = undefined;

        while (true) {
            const before_whitespace = self.pos;
            self.skipWhitespace();
            if (previous_attribute and self.pos == before_whitespace and self.pos < self.source.len and
                isNameByte(self.source[self.pos]))
            {
                const adjacent_start = self.pos;
                while (self.pos < self.source.len and isNameByte(self.source[self.pos])) : (self.pos += 1) {}
                return self.fail(.{ .start = adjacent_start, .end = self.pos }, "attributes must be separated by whitespace");
            }
            if (self.pos >= self.source.len) return self.fail(.{ .start = element_start, .end = self.source.len }, "unterminated opening tag");
            if (self.source[self.pos] == '>') {
                self.pos += 1;
                opening_end = self.pos;
                break;
            }
            if (self.source[self.pos] == '/') {
                const slash = self.pos;
                if (self.pos + 1 >= self.source.len or self.source[self.pos + 1] != '>') {
                    return self.fail(.{ .start = slash, .end = @min(slash + 1, self.source.len) }, "expected '>' after self-closing slash");
                }
                self.pos += 2;
                opening_end = self.pos;
                self_closing = true;
                break;
            }

            const attribute_start = self.pos;
            while (self.pos < self.source.len and isNameByte(self.source[self.pos])) : (self.pos += 1) {}
            if (self.pos == attribute_start) return self.fail(self.pointSpan(), "expected an attribute name");
            const attribute = self.source[attribute_start..self.pos];

            if (std.mem.eql(u8, attribute, "id")) {
                if (saw_id) return self.fail(.{ .start = attribute_start, .end = self.pos }, "duplicate id attribute");
                saw_id = true;
                id = try self.parseQuotedAttribute(attribute_start);
            } else if (std.mem.eql(u8, attribute, "class")) {
                if (saw_class) return self.fail(.{ .start = attribute_start, .end = self.pos }, "duplicate class attribute");
                saw_class = true;
                class = try self.parseQuotedAttribute(attribute_start);
            } else if (std.mem.eql(u8, attribute, "on:click")) {
                if (tag != .button) return self.fail(.{ .start = attribute_start, .end = self.pos }, "on:click is only supported on button");
                if (saw_click) return self.fail(.{ .start = attribute_start, .end = self.pos }, "duplicate on:click attribute");
                saw_click = true;
                click = try self.parseBindingAttribute(attribute_start);
            } else if (std.mem.eql(u8, attribute, "disabled")) {
                if (tag != .button) return self.fail(.{ .start = attribute_start, .end = self.pos }, "disabled is only supported on button");
                if (saw_disabled) return self.fail(.{ .start = attribute_start, .end = self.pos }, "duplicate disabled attribute");
                saw_disabled = true;
                disabled = try self.parseBindingAttribute(attribute_start);
            } else {
                return self.fail(.{ .start = attribute_start, .end = self.pos }, "unsupported attribute");
            }
            previous_attribute = true;
        }

        const element_index = self.elements.items.len;
        try self.append(&self.elements, .{
            .tag = tag,
            .span = .{ .start = element_start, .end = opening_end },
            .parent = parent,
            .id = id,
            .class = class,
            .click = click,
            .disabled = disabled,
        });

        var runtime_parts: std.ArrayList(Part) = .empty;
        defer if (!@inComptime()) runtime_parts.deinit(self.allocator);
        const parts = if (@inComptime()) &self.static_parts else &runtime_parts;
        const first_part = parts.items.len;

        if (!self_closing) {
            while (true) {
                if (self.pos >= self.source.len) {
                    return self.fail(.{ .start = element_start, .end = self.source.len }, "missing closing tag");
                }
                if (self.startsWith("<!--")) {
                    try self.consumeComment();
                    continue;
                }
                if (self.startsWith("</")) {
                    const closing_end = try self.parseClosingTag(tag);
                    self.elements.items[element_index].span.end = closing_end;
                    break;
                }
                if (self.source[self.pos] == '<') {
                    if (tag != .div) return self.fail(self.pointSpan(), "child elements are only supported under div");
                    _ = try self.parseElement(element_index, depth + 1);
                    continue;
                }
                if (tag == .div) {
                    const whitespace_start = self.pos;
                    self.skipWhitespace();
                    if (self.pos == whitespace_start) return self.fail(self.pointSpan(), "div may contain only child elements and whitespace");
                    continue;
                }
                try self.parseTextParts(parts);
            }
        }

        self.elements.items[element_index].parts = if (@inComptime())
            if (tag == .div) &.{} else parts.items[first_part..]
        else
            try parts.toOwnedSlice(self.allocator);
        return element_index;
    }

    fn parseQuotedAttribute(self: *Parser, attribute_start: usize) !Span {
        try self.consumeEquals(attribute_start);
        if (self.pos >= self.source.len or (self.source[self.pos] != '"' and self.source[self.pos] != '\'')) {
            return self.fail(self.pointSpan(), "id and class values must be quoted");
        }
        const quote = self.source[self.pos];
        self.pos += 1;
        const value_start = self.pos;
        while (self.pos < self.source.len and self.source[self.pos] != quote) : (self.pos += 1) {}
        if (self.pos == self.source.len) return self.fail(.{ .start = value_start - 1, .end = self.source.len }, "unterminated quoted attribute");
        const value = Span{ .start = value_start, .end = self.pos };
        self.pos += 1;
        return value;
    }

    fn parseBindingAttribute(self: *Parser, attribute_start: usize) !Span {
        try self.consumeEquals(attribute_start);
        return self.parseBracedIdentifier();
    }

    fn consumeEquals(self: *Parser, attribute_start: usize) !void {
        self.skipWhitespace();
        if (self.pos >= self.source.len or self.source[self.pos] != '=') {
            return self.fail(.{ .start = attribute_start, .end = self.pos }, "attribute requires a value");
        }
        self.pos += 1;
        self.skipWhitespace();
    }

    fn parseBracedIdentifier(self: *Parser) !Span {
        if (self.pos >= self.source.len or self.source[self.pos] != '{') return self.fail(self.pointSpan(), "binding value must use {identifier}");
        const open = self.pos;
        const value_start = open + 1;
        var close = value_start;
        while (close < self.source.len and self.source[close] != '}' and self.source[close] != '<') : (close += 1) {}
        if (close >= self.source.len or self.source[close] != '}') {
            return self.fail(.{ .start = open, .end = close }, "unmatched binding brace");
        }
        const binding = trimSpan(self.source, .{ .start = value_start, .end = close });
        if (!isIdentifier(self.source[binding.start..binding.end])) {
            const invalid = if (binding.start == binding.end) Span{ .start = open, .end = close + 1 } else binding;
            return self.fail(invalid, "binding must be a named ASCII identifier");
        }
        self.pos = close + 1;
        return binding;
    }

    fn parseTextParts(self: *Parser, parts: *std.ArrayList(Part)) !void {
        var literal_start = self.pos;
        while (self.pos < self.source.len and self.source[self.pos] != '<') {
            if (self.source[self.pos] == '}') return self.fail(self.pointSpan(), "unmatched binding close brace");
            if (self.source[self.pos] == '{') {
                if (self.pos > literal_start) try self.append(parts, .{ .literal = .{ .start = literal_start, .end = self.pos } });
                const binding = try self.parseBracedIdentifier();
                try self.append(parts, .{ .binding = binding });
                literal_start = self.pos;
                continue;
            }
            self.pos += 1;
        }
        if (self.pos > literal_start) try self.append(parts, .{ .literal = .{ .start = literal_start, .end = self.pos } });
    }

    fn parseClosingTag(self: *Parser, expected: Tag) !usize {
        const start = self.pos;
        self.pos += 2;
        const name_start = self.pos;
        while (self.pos < self.source.len and isNameByte(self.source[self.pos])) : (self.pos += 1) {}
        if (self.pos == name_start) return self.fail(self.pointSpan(), "expected a closing tag name");
        const name = self.source[name_start..self.pos];
        const closing_tag = tagFromName(name) orelse return self.fail(.{ .start = name_start, .end = self.pos }, "unknown closing tag");
        self.skipWhitespace();
        if (self.pos >= self.source.len or self.source[self.pos] != '>') return self.fail(self.pointSpan(), "expected '>' after closing tag name");
        self.pos += 1;
        if (closing_tag != expected) return self.fail(.{ .start = start, .end = self.pos }, "mismatched closing tag");
        return self.pos;
    }
};

fn isWhitespace(byte: u8) bool {
    return byte == ' ' or byte == '\t' or byte == '\n' or byte == '\r' or byte == 0x0c;
}

fn isNameByte(byte: u8) bool {
    return (byte >= 'a' and byte <= 'z') or (byte >= 'A' and byte <= 'Z') or
        (byte >= '0' and byte <= '9') or byte == '_' or byte == '-' or byte == ':';
}

fn tagFromName(name: []const u8) ?Tag {
    if (std.mem.eql(u8, name, "div")) return .div;
    if (std.mem.eql(u8, name, "p")) return .p;
    if (std.mem.eql(u8, name, "span")) return .span;
    if (std.mem.eql(u8, name, "button")) return .button;
    return null;
}

fn isIdentifier(name: []const u8) bool {
    if (name.len == 0) return false;
    for (name, 0..) |byte, index| {
        const letter = (byte >= 'a' and byte <= 'z') or (byte >= 'A' and byte <= 'Z') or byte == '_';
        if (index == 0) {
            if (!letter) return false;
        } else if (!letter and !(byte >= '0' and byte <= '9')) {
            return false;
        }
    }
    inline for (.{
        "align",     "allowzero", "and",         "anyframe",       "anytype",  "asm",      "async",       "await",  "break",
        "callconv",  "catch",     "comptime",    "const",          "continue", "defer",    "else",        "enum",   "errdefer",
        "error",     "export",    "extern",      "false",          "fn",       "for",      "if",          "inline", "linksection",
        "noalias",   "noinline",  "nosuspend",   "null",           "opaque",   "or",       "orelse",      "packed", "pub",
        "resume",    "return",    "struct",      "suspend",        "switch",   "test",     "threadlocal", "true",   "try",
        "undefined", "union",     "unreachable", "usingnamespace", "var",      "volatile", "while",
    }) |keyword| {
        if (std.mem.eql(u8, name, keyword)) return false;
    }
    return true;
}

fn trimSpan(source: []const u8, span: Span) Span {
    var start = span.start;
    var end = span.end;
    while (start < end and isWhitespace(source[start])) : (start += 1) {}
    while (end > start and isWhitespace(source[end - 1])) : (end -= 1) {}
    return .{ .start = start, .end = end };
}

fn invalidUtf8(source: []const u8) ?Span {
    var i: usize = 0;
    while (i < source.len) {
        const first = source[i];
        if (first <= 0x7f) {
            i += 1;
            continue;
        }

        const continuation_count: usize = if (first >= 0xc2 and first <= 0xdf)
            1
        else if (first >= 0xe0 and first <= 0xef)
            2
        else if (first >= 0xf0 and first <= 0xf4)
            3
        else
            return .{ .start = i, .end = i + 1 };

        var j: usize = 1;
        while (j <= continuation_count) : (j += 1) {
            if (i + j >= source.len) return .{ .start = i, .end = source.len };
            const byte = source[i + j];
            if (byte < 0x80 or byte > 0xbf) return .{ .start = i + j, .end = i + j + 1 };
            if (j == 1 and ((first == 0xe0 and byte < 0xa0) or (first == 0xed and byte > 0x9f) or
                (first == 0xf0 and byte < 0x90) or (first == 0xf4 and byte > 0x8f)))
            {
                return .{ .start = i + j, .end = i + j + 1 };
            }
        }
        i += continuation_count + 1;
    }
    return null;
}

test "parses preorder elements, quoted attributes, and text bindings" {
    const source = "<!--before--><div id=\"root\" class=\"app\">\n<p id='greeting'>Hello { name }!</p>\n<button on:click={ increment } disabled={ is_disabled }>Go</button>\n<span class=\"value\">{count}</span>\n</div><!--after-->";
    var diagnostic: ?Diagnostic = null;
    var document = try parse(std.testing.allocator, source, &diagnostic);
    defer document.deinit();

    try std.testing.expect(diagnostic == null);
    try std.testing.expectEqual(@as(usize, 4), document.elements.len);
    try std.testing.expectEqual(Tag.div, document.elements[0].tag);
    try std.testing.expectEqual(@as(?usize, null), document.elements[0].parent);
    try std.testing.expectEqual(Tag.p, document.elements[1].tag);
    try std.testing.expectEqual(@as(?usize, 0), document.elements[1].parent);
    try std.testing.expectEqual(Tag.button, document.elements[2].tag);
    try std.testing.expectEqual(Tag.span, document.elements[3].tag);

    try expectSlice(source, document.elements[0].id.?, "root");
    try expectSlice(source, document.elements[0].class.?, "app");
    try expectSlice(source, document.elements[1].id.?, "greeting");
    try expectSlice(source, document.elements[2].click.?, "increment");
    try expectSlice(source, document.elements[2].disabled.?, "is_disabled");
    try expectSlice(source, document.elements[3].class.?, "value");
    try expectSlice(source, document.elements[0].span, "<div id=\"root\" class=\"app\">\n<p id='greeting'>Hello { name }!</p>\n<button on:click={ increment } disabled={ is_disabled }>Go</button>\n<span class=\"value\">{count}</span>\n</div>");

    const p_parts = document.elements[1].parts;
    try std.testing.expectEqual(@as(usize, 3), p_parts.len);
    try expectSlice(source, p_parts[0].literal, "Hello ");
    try expectSlice(source, p_parts[1].binding, "name");
    try expectSlice(source, p_parts[2].literal, "!");
    try expectSlice(source, document.elements[2].parts[0].literal, "Go");
    try expectSlice(source, document.elements[3].parts[0].binding, "count");
}

test "parses self-closing elements and ignores comments" {
    const source = "<!--head--><div><span class='icon'/><!--between--></div>";
    var diagnostic: ?Diagnostic = null;
    var document = try parse(std.testing.allocator, source, &diagnostic);
    defer document.deinit();

    try std.testing.expectEqual(@as(usize, 2), document.elements.len);
    try std.testing.expectEqual(Tag.span, document.elements[1].tag);
    try expectSlice(source, document.elements[1].span, "<span class='icon'/>");
    try std.testing.expectEqual(@as(usize, 0), document.elements[1].parts.len);
}

test "reports malformed markup with useful spans" {
    const Case = struct { source: []const u8, expected: []const u8 };
    const cases = [_]Case{
        .{ .source = "<div id=\"a\" id=\"b\"/>", .expected = "id" },
        .{ .source = "<div><p>x</div></div>", .expected = "</div>" },
        .{ .source = "<wat/>", .expected = "wat" },
        .{ .source = "<p>{name</p>", .expected = "{name" },
        .{ .source = "<p>{1bad}</p>", .expected = "1bad" },
        .{ .source = "<p>{true}</p>", .expected = "true" },
    };

    for (cases) |case| {
        var diagnostic: ?Diagnostic = null;
        try std.testing.expectError(error.InvalidMarkup, parse(std.testing.allocator, case.source, &diagnostic));
        try std.testing.expect(diagnostic != null);
        try expectSlice(case.source, diagnostic.?.span, case.expected);
    }
}

test "rejects adjacent attributes with a span on the second attribute" {
    const source = "<p id=\"x\"class=\"foo\">text</p>";
    const class_start = std.mem.indexOf(u8, source, "class").?;
    var diagnostic: ?Diagnostic = null;

    try std.testing.expectError(error.InvalidMarkup, parse(std.testing.allocator, source, &diagnostic));
    try std.testing.expect(diagnostic != null);
    try std.testing.expectEqual(class_start, diagnostic.?.span.start);
    try std.testing.expectEqual(class_start + "class".len, diagnostic.?.span.end);
    try expectSlice(source, diagnostic.?.span, "class");
}

test "rejects unsupported attributes, content models, and extra roots" {
    const cases = [_][]const u8{
        "<p onclick={go}>x</p>",
        "<button disabled>x</button>",
        "<div>text<p>x</p></div>",
        "<span><b>x</b></span>",
        "<p>x</p><p>y</p>",
        "<p>{foo.bar}</p>",
    };
    for (cases) |source| {
        var diagnostic: ?Diagnostic = null;
        try std.testing.expectError(error.InvalidMarkup, parse(std.testing.allocator, source, &diagnostic));
        try std.testing.expect(diagnostic != null);
    }
}

test "rejects nesting beyond the configured limit" {
    var source: [max_nesting * 11 + 11]u8 = undefined;
    var len: usize = 0;
    for (0..max_nesting + 1) |_| {
        @memcpy(source[len..][0..5], "<div>");
        len += 5;
    }
    for (0..max_nesting + 1) |_| {
        @memcpy(source[len..][0..6], "</div>");
        len += 6;
    }
    const markup = source[0..len];
    var diagnostic: ?Diagnostic = null;
    try std.testing.expectError(error.InvalidMarkup, parse(std.testing.allocator, markup, &diagnostic));
    try std.testing.expect(diagnostic != null);
    try expectSlice(markup, diagnostic.?.span, "<");
}

test "rejects invalid UTF-8" {
    const source = [_]u8{ '<', 'p', '>', 0xff, '<', '/', 'p', '>' };
    var diagnostic: ?Diagnostic = null;
    try std.testing.expectError(error.InvalidMarkup, parse(std.testing.allocator, &source, &diagnostic));
    try std.testing.expect(diagnostic != null);
    try expectSlice(&source, diagnostic.?.span, "\xff");
}

fn expectSlice(source: []const u8, span: Span, expected: []const u8) !void {
    try std.testing.expect(span.start <= span.end);
    try std.testing.expect(span.end <= source.len);
    try std.testing.expectEqualStrings(expected, source[span.start..span.end]);
}
