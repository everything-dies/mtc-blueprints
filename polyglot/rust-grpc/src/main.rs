use std::env;
use tonic::metadata::MetadataValue;
use tonic::Request;

pub mod blueprints {
    pub mod v1 {
        tonic::include_proto!("blueprints.v1");
    }
}

use blueprints::v1::service_client::ServiceClient;
use blueprints::v1::{
    ConfirmReservationBody, ConfirmReservationRequest, HoldReservationBody, HoldReservationRequest,
    IndexCatalogTermBody, IndexCatalogTermRequest, SuggestTermsRequest,
};

fn authed<T>(msg: T, token: &str) -> Result<Request<T>, Box<dyn std::error::Error>> {
    let mut req = Request::new(msg);
    let header: MetadataValue<_> = format!("Bearer {token}").parse()?;
    req.metadata_mut().insert("authorization", header);
    Ok(req)
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let addr = env::var("MTC_GRPC_ADDR").unwrap_or_else(|_| "http://127.0.0.1:8080".to_string());
    let mut client = ServiceClient::connect(addr.clone()).await?;

    // 1. Index one term for tenant "acme" and one for tenant "globex" over binary HTTP/2 gRPC.
    let acme_idx = client
        .index_catalog_term(authed(
            IndexCatalogTermRequest {
                body: Some(IndexCatalogTermBody {
                    term: "rust-tonic-bridge".to_string(),
                    weight: 500,
                }),
            },
            "acme-token",
        )?)
        .await?
        .into_inner();
    let acme_term_id = acme_idx
        .data
        .as_ref()
        .map(|d| d.term_id.clone())
        .unwrap_or_default();
    assert!(!acme_term_id.is_empty(), "expected non-empty acme term_id");

    client
        .index_catalog_term(authed(
            IndexCatalogTermRequest {
                body: Some(IndexCatalogTermBody {
                    term: "rust-globex-secret".to_string(),
                    weight: 999,
                }),
            },
            "globex-token",
        )?)
        .await?;

    // 2. Query SuggestTerms as "acme": PG 17 FORCE RLS must hide "globex"'s row.
    let suggest = client
        .suggest_terms(authed(
            SuggestTermsRequest {
                prefix: "rust".to_string(),
                limit: 10,
            },
            "acme-token",
        )?)
        .await?
        .into_inner();

    let terms: Vec<String> = suggest
        .data
        .map(|d| d.terms.into_iter().map(|t| t.term).collect())
        .unwrap_or_default();
    assert_eq!(
        terms,
        vec!["rust-tonic-bridge".to_string()],
        "FORCE RLS violation or unexpected suggest result: {terms:?}"
    );

    // 3. Hold and confirm a reservation over binary HTTP/2 gRPC with optimistic concurrency.
    let held = client
        .hold_reservation(authed(
            HoldReservationRequest {
                listing_id: "villa-rust-1".to_string(),
                body: Some(HoldReservationBody {
                    guest_id: "rust-guest-1".to_string(),
                    check_in: "2027-08-01".to_string(),
                    check_out: "2027-08-05".to_string(),
                }),
            },
            "acme-token",
        )?)
        .await?
        .into_inner();

    let held_data = held.data.expect("expected HoldReservationOutput");
    assert_eq!(held_data.status, "held");
    assert!(!held_data.reservation_id.is_empty());

    client
        .confirm_reservation(authed(
            ConfirmReservationRequest {
                reservation_id: held_data.reservation_id.clone(),
                body: Some(ConfirmReservationBody {
                    expected_version: 1,
                }),
            },
            "acme-token",
        )?)
        .await?;

    println!(
        "rust-grpc: verified binary HTTP/2 gRPC + PG 17 FORCE RLS against Go mtc-grpc gateway ({addr})"
    );
    Ok(())
}
