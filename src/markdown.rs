use pulldown_cmark::{Event, HeadingLevel, Options, Parser, Tag, TagEnd};
use serde::Serialize;
use std::collections::HashMap;
use unicode_normalization::UnicodeNormalization;

#[derive(Debug, Clone, Serialize)]
pub struct Heading {
    pub title: String,
    pub slug: String,
    pub level: usize,
    pub line: usize,
    pub end_line: usize,
}

pub struct Parsed {
    pub headings: Vec<Heading>,
    pub wiki_source: String,
    pub body_source: String,
}

pub fn parse(source: &str) -> Parsed {
    let front_end = frontmatter_end(source);
    let mut masked = source.as_bytes().to_vec();
    mask(&mut masked, 0..front_end);
    let body_source = String::from_utf8(masked.clone()).expect("masked UTF-8");
    let mut headings = Vec::new();
    let mut current: Option<(String, usize, usize)> = None;
    let mut counts = HashMap::<String, usize>::new();
    let mut code_start = None;
    for (event, range) in Parser::new_ext(&body_source, Options::all()).into_offset_iter() {
        match event {
            Event::Start(Tag::CodeBlock(_)) => code_start = Some(range.start),
            Event::End(TagEnd::CodeBlock) => {
                mask(
                    &mut masked,
                    code_start.take().unwrap_or(range.start)..range.end,
                );
            }
            Event::Code(text) => {
                if let Some(heading) = current.as_mut() {
                    heading.0.push_str(&text);
                }
                mask(&mut masked, range);
            }
            Event::Html(_) | Event::InlineHtml(_) => mask(&mut masked, range),
            Event::Start(Tag::Heading { level, .. }) => {
                current = Some((
                    String::new(),
                    level_number(level),
                    line_at(source, range.start),
                ))
            }
            Event::Text(text) if current.is_some() => current.as_mut().unwrap().0.push_str(&text),
            Event::SoftBreak | Event::HardBreak if current.is_some() => {
                current.as_mut().unwrap().0.push(' ')
            }
            Event::End(TagEnd::Heading(_)) => {
                if let Some((title, level, line)) = current.take() {
                    let base = slug(&title);
                    let count = counts.entry(base.clone()).or_default();
                    let id = if *count == 0 {
                        base
                    } else {
                        format!("{base}-{count}")
                    };
                    *count += 1;
                    headings.push(Heading {
                        title,
                        slug: id,
                        level,
                        line,
                        end_line: source.lines().count().max(1),
                    });
                }
            }
            _ => (),
        }
    }
    for i in 0..headings.len() {
        if let Some(next) = headings
            .iter()
            .skip(i + 1)
            .find(|h| h.level <= headings[i].level)
        {
            headings[i].end_line = next.line.saturating_sub(1);
        }
    }
    Parsed {
        headings,
        wiki_source: String::from_utf8(masked).expect("masked UTF-8"),
        body_source,
    }
}

fn mask(bytes: &mut [u8], range: std::ops::Range<usize>) {
    for b in &mut bytes[range] {
        if *b != b'\n' && *b != b'\r' {
            *b = b' ';
        }
    }
}

pub fn frontmatter_end(source: &str) -> usize {
    let bom = if source.starts_with('\u{feff}') {
        '\u{feff}'.len_utf8()
    } else {
        0
    };
    let source = &source[bom..];
    let mut offset = bom;
    let mut lines = source.split_inclusive('\n');
    let Some(first) = lines.next() else {
        return 0;
    };
    if first.trim_end() != "---" {
        return 0;
    }
    offset += first.len();
    for line in lines {
        offset += line.len();
        if matches!(line.trim_end(), "---" | "...") {
            return offset;
        }
    }
    0
}

pub fn line_at(source: &str, offset: usize) -> usize {
    source[..offset].bytes().filter(|b| *b == b'\n').count() + 1
}
pub fn slug(text: &str) -> String {
    let mut output = String::new();
    for c in text.nfkc().flat_map(char::to_lowercase) {
        if c.is_alphanumeric() || c == '_' || c == '-' {
            output.push(c);
        } else if c.is_whitespace() {
            output.push('-');
        }
    }
    output
}
fn level_number(level: HeadingLevel) -> usize {
    match level {
        HeadingLevel::H1 => 1,
        HeadingLevel::H2 => 2,
        HeadingLevel::H3 => 3,
        HeadingLevel::H4 => 4,
        HeadingLevel::H5 => 5,
        HeadingLevel::H6 => 6,
    }
}

pub fn excerpt(source: &str, line: usize, radius: usize) -> String {
    source
        .lines()
        .skip(line.saturating_sub(radius + 1))
        .take(radius * 2 + 1)
        .collect::<Vec<_>>()
        .join("\n")
}
