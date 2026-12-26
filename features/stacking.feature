# Derived from: apis/openapi.yaml (declarePackLevelStacking, getPackLevelStacking),
# docs/adr/0019, apis/asyncapi.yaml (ProductStackingDeclared)
@bdd
Feature: Stackability and orientation per pack level
  An INNER or CASE pack level may declare how it may be placed and how much weight it carries.
  It is a separate fact with its own event; a product that declares nothing behaves as before.
  The service clock reads 2026-10-06T15:00:00Z.

  Background:
    Given the product "SKU-1" is registered with description "Battery"
    And "SKU-1" has the each GTIN "4006381333931"
    And "SKU-1" has a case of 12 eaches with GTIN "24006381333935"

  Scenario: Declaring the stacking of a case
    When I PUT "/products/SKU-1/pack-levels/CASE/stacking" with body '{"orientation":"UPRIGHT","maxLoadOnTopG":0}'
    Then the response status is 201
    And the response field "orientation" is "UPRIGHT"
    And the response field "maxLoadOnTopG" is "0"
    And the response field "version" is "4"
    And the outbox event types end with "ProductStackingDeclared"
    And the last published "ProductStackingDeclared" event data is '{"sku":"SKU-1","level":"CASE","orientation":"UPRIGHT","max_load_on_top_g":0,"version":4}'
    And the last outbox message is a CloudEvent on topic "warehouse.product-master.events" keyed "SKU-1" about "SKU-1" at "2026-10-06T15:00:00Z" with data schema "urn:warehouse:product-master:events:ProductStackingDeclared:v1"
    When I GET "/products/SKU-1/pack-levels/CASE/stacking"
    Then the response status is 200
    And the response field "orientation" is "UPRIGHT"

  Scenario: Declaring the same stacking again changes nothing
    Given I PUT "/products/SKU-1/pack-levels/CASE/stacking" with body '{"orientation":"ANY","maxLoadOnTopG":5000}'
    When I PUT "/products/SKU-1/pack-levels/CASE/stacking" with body '{"orientation":"ANY","maxLoadOnTopG":5000}'
    Then the response status is 200
    And the response field "version" is "4"
    And the outbox holds 4 messages

  Scenario: A pallet level is refused
    When I PUT "/products/SKU-1/pack-levels/PALLET/stacking" with body '{"orientation":"ANY","maxLoadOnTopG":0}'
    Then the response status is 422
    And the problem type is "stacking-not-supported-for-level"
    And the outbox holds 3 messages

  Scenario: An unknown orientation is refused
    When I PUT "/products/SKU-1/pack-levels/CASE/stacking" with body '{"orientation":"SIDEWAYS","maxLoadOnTopG":0}'
    Then the response status is 400
    And the problem type is "invalid-stacking"

  Scenario: A missing load on top is refused rather than read as zero
    When I PUT "/products/SKU-1/pack-levels/CASE/stacking" with body '{"orientation":"ANY"}'
    Then the response status is 400
    And the problem type is "malformed-request"

  Scenario: A level the product does not have
    When I PUT "/products/SKU-1/pack-levels/INNER/stacking" with body '{"orientation":"ANY","maxLoadOnTopG":0}'
    Then the response status is 404
    And the problem type is "pack-level-not-found"

  Scenario: Superseding the case GTIN ends its stacking
    Given I PUT "/products/SKU-1/pack-levels/CASE/stacking" with body '{"orientation":"ANY","maxLoadOnTopG":5000}'
    And I PUT "/products/SKU-1/pack-levels/CASE" with body '{"gtin":"34006381333932","childGtin":"4006381333931","qtyOfChild":24}'
    When I GET "/products/SKU-1/pack-levels/CASE/stacking"
    Then the response status is 404
    And the problem type is "stacking-not-declared"

  Scenario: A product without stacking emits the same events and answers as before
    Then the outbox event types are "ProductRegistered, ProductPackLevelDeclared, ProductPackLevelDeclared"
    When I GET "/products/SKU-1/pack-levels"
    Then the response status is 200
    And the response field "version" is "3"
    When I GET "/products/SKU-1/pack-levels/CASE/stacking"
    Then the response status is 404
    And the problem type is "stacking-not-declared"
