//! Writes the dull part of what is kept in the database and of what travels as JSON.
//!
//! `#[record("stations")]` makes a table out of a struct: a field is a column with its name, and its type says the rest. What does not fit:
//!
//! - `#[col(json)]`: any type, as JSON
//! - `#[col(secret)]`: a text, sealed; together with `json`, anything else, sealed
//! - `#[col(uuid)]`: a text here, a UUID there
//! - `#[col(auto)]`: when it is empty, the database chooses it
//! - `#[col(key)]`: instead of `id`
//! - `#[col(name = "from_sec")]`: called in another way there
//! - `#[col(link)]`: the number of a row of another table; 0, which is nobody, is NULL there
//! - `#[col(none)]`: it is not in the database
//!
//! `#[shape]` is for the values inside a JSON: whatever is missing is empty.

use proc_macro::TokenStream;
use quote::quote;
use syn::{Attribute, Field, ItemStruct, LitStr, Type, parse_macro_input};

#[proc_macro_attribute]
pub fn shape(_: TokenStream, item: TokenStream) -> TokenStream {
    let item = proc_macro2::TokenStream::from(item);
    quote! {
        #[derive(Clone, Debug, Default, PartialEq, ::serde::Serialize, ::serde::Deserialize)]
        #[serde(default)]
        #item
    }
    .into()
}

#[derive(Default)]
struct Column {
    json: bool,
    secret: bool,
    uuid: bool,
    auto: bool,
    key: bool,
    none: bool,
    link: bool,
    name: Option<String>,
}

/// Reads `#[col(...)]` and takes it away.
fn column(f: &mut Field) -> syn::Result<Column> {
    let mut c = Column::default();
    for a in f.attrs.extract_if(.., |a| a.path().is_ident("col")) {
        a.parse_nested_meta(|m| {
            let what = m.path.get_ident().map(|i| i.to_string()).unwrap_or_default();
            match what.as_str() {
                "json" => c.json = true,
                "secret" => c.secret = true,
                "uuid" => c.uuid = true,
                "auto" => c.auto = true,
                "key" => c.key = true,
                "none" => c.none = true,
                "link" => c.link = true,
                "name" => c.name = Some(m.value()?.parse::<LitStr>()?.value()),
                _ => return Err(m.error("not known")),
            }
            Ok(())
        })?;
    }
    Ok(c)
}

/// How a field is called in JSON. None: it is not there.
fn json_name(name: &str, attrs: &[Attribute]) -> syn::Result<Option<String>> {
    let mut out = Some(name.to_string());
    for a in attrs.iter().filter(|a| a.path().is_ident("serde")) {
        a.parse_nested_meta(|m| {
            if m.path.is_ident("skip") {
                out = None;
            } else if m.path.is_ident("rename") {
                out = Some(m.value()?.parse::<LitStr>()?.value());
            } else if m.input.peek(syn::Token![=]) {
                m.value()?.parse::<LitStr>()?;
            }
            Ok(())
        })?;
    }
    Ok(out)
}

/// The type inside `Option<...>`.
fn inner(t: &Type) -> Option<&Type> {
    let Type::Path(p) = t else { return None };
    let s = p.path.segments.last().filter(|s| s.ident == "Option")?;
    let syn::PathArguments::AngleBracketed(a) = &s.arguments else { return None };
    match a.args.first()? {
        syn::GenericArgument::Type(t) => Some(t),
        _ => None,
    }
}

fn sql(t: &Type) -> Option<&'static str> {
    Some(match quote!(#t).to_string().replace(' ', "").as_str() {
        "bool" => "boolean",
        "i64" => "bigint",
        "f64" => "numeric",
        "String" => "text",
        "Time" => "timestamp with time zone",
        "Vec<u8>" => "bytea",
        _ => return None,
    })
}

#[proc_macro_attribute]
pub fn record(args: TokenStream, item: TokenStream) -> TokenStream {
    let table = parse_macro_input!(args as LitStr).value();
    let mut item = parse_macro_input!(item as ItemStruct);
    match expand(&table, &mut item) {
        Ok(t) => t.into(),
        Err(e) => e.into_compile_error().into(),
    }
}

fn expand(table: &str, item: &mut ItemStruct) -> syn::Result<proc_macro2::TokenStream> {
    let me = item.ident.clone();
    let (mut select, mut columns) = (vec![], vec![]);
    let (mut read, mut write, mut empty, mut adopt, mut merge, mut stamp) = (vec![], vec![], vec![], vec![], vec![], vec![]);
    let mut key = None;
    let (mut derived, mut number, mut station) = (vec![], quote! { 0 }, quote! {});
    for f in item.fields.iter_mut() {
        let c = column(f)?;
        let id = f.ident.clone().unwrap();
        let field = id.to_string().trim_start_matches("r#").to_string();
        let option = inner(&f.ty);
        let plain = option.unwrap_or(&f.ty);
        if let Some(json) = json_name(&field, &f.attrs)? {
            if c.none {
                derived.push(json.clone());
            }
            merge.push(if option.is_some() || sql(plain).is_some() {
                quote! { if let Some(v) = from.remove(#json) { self.#id = ::data::loose(v).map_err(|e| ::data::bad(#json, e))?; } }
            } else {
                quote! { if let Some(v) = from.remove(#json) { ::data::merge(&mut self.#id, v).map_err(|e| ::data::bad(#json, e))?; } }
            });
        }
        if c.none {
            continue;
        }
        let name = c.name.clone().unwrap_or(field.clone());
        let at = columns.len();
        let place = format!("{table}.{name}");
        let kind = if c.uuid {
            "uuid"
        } else if c.json {
            "jsonb"
        } else {
            sql(plain).ok_or_else(|| syn::Error::new_spanned(&f.ty, "say how it is kept: json, or none"))?
        };
        select.push(match kind {
            "numeric" => format!("{table}.\"{name}\"::float8"),
            "uuid" => format!("{table}.\"{name}\"::text"),
            _ => format!("{table}.\"{name}\""),
        });
        let cast = match kind {
            "numeric" => "::float8",
            "uuid" => "::text::uuid",
            _ => "",
        };
        let is_key = c.key || field == "id";
        if is_key && kind == "bigint" {
            number = quote! { self.#id };
        }
        if field == "station_id" && kind == "bigint" && option.is_none() {
            station = quote! { self.#id = _id; };
        }
        let (secret, auto) = (c.secret, c.auto || is_key && kind == "bigint");
        columns.push(quote! { ::data::Column { name: #name, sql: #kind, cast: #cast, secret: #secret } });
        read.push(match (c.json, c.secret) {
            (true, true) => quote! { #id: ::data::read_sealed(row, #at, #place, vault)? },
            (true, false) => quote! { #id: ::data::read_json(row, #at)? },
            (false, true) => quote! { #id: vault.read(#place, &row.try_get::<_, Option<String>>(#at)?.unwrap_or_default()) },
            (false, false) if option.is_some() => quote! { #id: row.try_get(#at)? },
            (false, false) => quote! { #id: row.try_get::<_, Option<#plain>>(#at)?.unwrap_or_default() },
        });
        write.push(match (c.json, c.secret) {
            (true, true) => quote! { Box::new(::data::write_sealed(&self.#id, #place, vault)) },
            (true, false) => quote! { Box::new(::serde_json::to_value(&self.#id).unwrap_or_default()) },
            (false, true) => quote! { Box::new(vault.seal(#place, &self.#id)) },
            (false, false) if c.link => quote! { Box::new((self.#id != 0).then_some(self.#id)) },
            (false, false) => quote! { Box::new(self.#id.clone()) },
        });
        if auto {
            let ty = &f.ty;
            empty.push(quote! { #at => self.#id == <#ty as Default>::default() });
            adopt.push(quote! { self.#id = _fresh.#id; });
        }
        match field.as_str() {
            "created_at" if option.is_none() => stamp.push(quote! { if _new && self.created_at.is_zero() { self.created_at = _now; } }),
            "updated_at" if option.is_none() => stamp.push(quote! { self.updated_at = _now; }),
            _ => {}
        }
        if is_key {
            key = Some(at);
        }
    }
    let key = key.ok_or_else(|| syn::Error::new_spanned(&me, "there is no key"))?;
    let select = select.join(", ");
    let fields = item.fields.len();
    let rest = (fields > read.len()).then(|| quote! { ..Default::default() });
    Ok(quote! {
        #[derive(Clone, Debug, Default, PartialEq, ::serde::Serialize, ::serde::Deserialize)]
        #[serde(default)]
        #item

        impl ::data::Record for #me {
            const TABLE: &'static str = #table;
            const SELECT: &'static str = #select;
            const COLUMNS: &'static [::data::Column] = &[#(#columns),*];
            const KEY: usize = #key;
            const DERIVED: &'static [&'static str] = &[#(#derived),*];

            fn row_id(&self) -> i64 {
                #number
            }

            fn set_station(&mut self, _id: i64) {
                #station
            }

            fn read(row: &::data::Row, vault: &::data::Vault) -> Result<Self, ::data::Error> {
                Ok(#me { #(#read,)* #rest })
            }

            fn write(&self, vault: &::data::Vault) -> Vec<::data::Value> {
                vec![#(#write),*]
            }

            fn chosen_there(&self, column: usize) -> bool {
                match column { #(#empty,)* _ => false }
            }

            fn adopt(&mut self, _fresh: Self) {
                #(#adopt)*
            }

            fn stamp(&mut self, _new: bool, _now: ::data::Time) {
                #(#stamp)*
            }

            fn merge(&mut self, from: &mut ::data::Map) -> Result<(), String> {
                #(#merge)*
                Ok(())
            }
        }
    })
}
