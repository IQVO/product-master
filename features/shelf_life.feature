# Derived from: apis/openapi.yaml (declareProductShelfLife, getProductShelfLife),
# docs/adr/0020, apis/asyncapi.yaml (ProductShelfLifeDeclared)
@bdd
Feature: Shelf life per product
  A product may declare what the date on its goods means and how many days must remain when the
  goods arrive and when they leave. Declaring NONE says the product is not date-controlled, which
  is not the same as never having declared anything. The rule is a separate fact with its own
  event; a product that declares nothing behaves as before.
  The service clock reads 2026-10-06T15:00:00Z.

  Background:
    Given the product "SKU-1" is registered with description "Milk"

  Scenario: Declaring the shelf life of a product
    When I PUT "/products/SKU-1/shelf-life" with body '{"dateBasis":"BEST_BEFORE","totalShelfLifeDays":365,"minDaysAtReceipt":180,"minDaysAtShip":30}'
    Then the response status is 201
    And the response field "dateBasis" is "BEST_BEFORE"
    And the response field "totalShelfLifeDays" is "365"
    And the response field "version" is "2"
    And the outbox event types are "ProductRegistered, ProductShelfLifeDeclared"
    And the last published "ProductShelfLifeDeclared" event data is '{"sku":"SKU-1","date_basis":"BEST_BEFORE","total_shelf_life_days":365,"min_days_at_receipt":180,"min_days_at_ship":30,"version":2}'
    And the last outbox message is a CloudEvent on topic "warehouse.product-master.events" keyed "SKU-1" about "SKU-1" at "2026-10-06T15:00:00Z" with data schema "urn:warehouse:product-master:events:ProductShelfLifeDeclared:v1"
    When I GET "/products/SKU-1/shelf-life"
    Then the response status is 200
    And the response field "minDaysAtReceipt" is "180"
    And the response field "minDaysAtShip" is "30"

  Scenario: Only the date basis is required
    When I PUT "/products/SKU-1/shelf-life" with body '{"dateBasis":"EXPIRY"}'
    Then the response status is 201
    And the response field "totalShelfLifeDays" is absent
    And the response field "minDaysAtReceipt" is "0"
    And the response field "minDaysAtShip" is "0"

  Scenario: Declaring the same shelf life again changes nothing
    Given I PUT "/products/SKU-1/shelf-life" with body '{"dateBasis":"EXPIRY","minDaysAtReceipt":20}'
    When I PUT "/products/SKU-1/shelf-life" with body '{"dateBasis":"EXPIRY","minDaysAtReceipt":20,"minDaysAtShip":0}'
    Then the response status is 200
    And the response field "version" is "2"
    And the outbox holds 2 messages

  Scenario: A product that is not date-controlled says so
    When I PUT "/products/SKU-1/shelf-life" with body '{"dateBasis":"NONE"}'
    Then the response status is 201
    And the last published "ProductShelfLifeDeclared" event data is '{"sku":"SKU-1","date_basis":"NONE","min_days_at_receipt":0,"min_days_at_ship":0,"version":2}'
    When I GET "/products/SKU-1/shelf-life"
    Then the response status is 200
    And the response field "dateBasis" is "NONE"

  Scenario Outline: A rule that contradicts itself is refused
    When I PUT "/products/SKU-1/shelf-life" with body '<body>'
    Then the response status is 400
    And the problem type is "<problem>"
    And the outbox holds 1 messages

    Examples:
      | body                                                             | problem            |
      | {"dateBasis":"EXPIRY","minDaysAtReceipt":5,"minDaysAtShip":6}      | invalid-shelf-life |
      | {"dateBasis":"EXPIRY","totalShelfLifeDays":9,"minDaysAtReceipt":10} | invalid-shelf-life |
      | {"dateBasis":"NONE","totalShelfLifeDays":30}                       | invalid-shelf-life |
      | {"dateBasis":"HARVEST"}                                            | invalid-shelf-life |
      | {"dateBasis":"EXPIRY","minDaysAtReceipt":null}                     | malformed-request  |

  Scenario: An unknown SKU has no shelf life to declare or read
    When I PUT "/products/SKU-404/shelf-life" with body '{"dateBasis":"NONE"}'
    Then the response status is 404
    And the problem type is "product-not-found"
    When I GET "/products/SKU-404/shelf-life"
    Then the response status is 404
    And the problem type is "product-not-found"

  Scenario: A product without a shelf life emits the same events and answers as before
    Then the outbox event types are "ProductRegistered"
    When I GET "/products/SKU-1"
    Then the response status is 200
    And the response field "version" is "1"
    And the response field "shelfLife" is absent
    When I GET "/products/SKU-1/shelf-life"
    Then the response status is 404
    And the problem type is "shelf-life-not-declared"
