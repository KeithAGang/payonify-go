# Payonify payments

The language of the Payonify payments API as this SDK speaks it: who pays, who gets paid, and how money moves between them. Where the API names a concept, its word wins, so Go names can mirror the wire. Our own terms fill only the gaps the API never names. Settled 2026-12-19.

## Relationships

```mermaid
erDiagram
    PROJECT ||--o{ CHARGE : collects
    PROJECT ||--o{ CHECKOUT_SESSION : opens
    PROJECT ||--o{ PAYOUT : "sends (standard project)"
    PROJECT ||--o| RELAY_BALANCE : "holds (Relay project)"
    PROJECT ||--o{ EVENT : "is sent"
    CUSTOMER ||--o{ CHARGE : pays
    CHECKOUT_SESSION ||--|| CHARGE : "creates (open question)"
    CHARGE ||--o| REFUND : "refunded by (at most once)"
    CHARGE }o--o| RELAY_BALANCE : "credits (Relay)"
    RELAY_BALANCE ||--o{ TRANSFER : funds
    RELAY_BALANCE ||--o{ REFUND : "funds (Relay)"
    RECIPIENT ||--o{ PAYOUT : receives
    RECIPIENT ||--o{ TRANSFER : receives
    PAYOUT ||--o| REVERSAL : "reversed by (at most once)"
    TRANSFER ||--o| REVERSAL : "reversed by (at most once)"
```

- An **Event** is about exactly one Charge, Checkout session, Refund, Payout, Transfer or Reversal. A diagram can't draw "one of six", so it isn't shown above.
- A **Reversal** targets exactly one Payout or one Transfer, never both.
- A **Transfer** is funded by the **Relay balance** as a whole, never by a particular **Charge**. Refunding a Charge leaves any Transfer alone; pulling a seller's money back takes a **Reversal**.
- A **Project** is either standard (it pays out with **Payouts**) or Relay (it pays out with **Transfers**), never both.
- **Customer** and **Recipient** are people, not API objects. They appear only as phone numbers and names.

## Language

### Parties and setup

**Project**:
A merchant's integration with Payonify. It has its own keys, its own webhook URL and its own money, and it is either a standard project or a **Relay project**.
_Avoid_: Account, merchant, app

**Relay project**:
A **Project** set up as a marketplace. It collects into a **Relay balance** and pays sellers with **Transfers** instead of **Payouts**.
_Avoid_: Marketplace project, platform

**Mode**:
Whether a call moves real money (live) or simulated money (test). The key's prefix decides it.

**Test number**:
A phone number, or O'mari's OTP, that test **Mode** answers with a fixed outcome; for example, an EcoCash **Charge** to `771111111` succeeds in about 8 s. `payonifytest` names each one and says whether the live suite has seen it.
_Avoid_: Magic number, sandbox number
_Avoid_: Environment, sandbox

**Customer**:
The person who pays a **Charge**.
_Avoid_: Payer, buyer, user

**Recipient**:
The person who receives a **Payout** or a **Transfer**.
_Avoid_: Beneficiary, payee, destination

### Collecting money

**Charge**:
One attempt to take money from a **Customer** through one **Payment method**.
_Avoid_: Payment, transaction, collection

**Payment method**:
How the **Customer** pays a **Charge**: mobile money through a **Provider**, or a card.
_Avoid_: Channel, source

**Source**:
Where a **Charge** was started: a point of sale, the web, a mobile app or USSD. It says nothing about how the **Customer** pays.
_Avoid_: Channel, origin, payment method

**Local number**:
A Zimbabwean mobile number written without the country code: nine digits starting with 7, such as 772111111.
_Avoid_: Phone, MSISDN, mobile

**Payment code**:
The code an InnBucks **Customer** pays in their app or by USSD to complete a **Charge**. It expires.
_Avoid_: Token, voucher, reference

**Provider**:
A mobile money network that moves the funds: EcoCash, OneMoney, InnBucks or O'mari.
_Avoid_: Network, wallet, operator

**Checkout session**:
A Payonify-hosted payment page for a fixed basket of **Line items**. Creating it also creates its **Charge** (`charge_reference`, in `requires_payment_method`), which collects the money when the **Customer** pays. Expiring the session leaves that **Charge** unpaid, not cancelled (seen live 2026-12-21).
_Avoid_: Checkout, payment page, order

**Line item**:
One priced entry in a **Checkout session**'s basket.
_Avoid_: Product, item

**Refund**:
The return of a **Charge**'s full collected sum, fee included, to its **Customer**. Only EcoCash and O'mari payments can be refunded through the API.
_Avoid_: Reversal, chargeback, return

### Paying out money

**Payout**:
Money sent from a standard **Project**'s own **B2C wallet** to a **Recipient**.
_Avoid_: Disbursement, withdrawal, transfer

**B2C wallet**:
A standard **Project**'s own funds held with a **Provider**, from which **Payouts** are paid.
_Avoid_: Float, balance

**Transfer**:
Money sent from a **Relay balance** to a **Recipient**, usually a seller, with an optional **Application fee** kept back.
_Avoid_: Payout, split, settlement

**Application fee**:
The share of a **Transfer** that the **Relay project** keeps for itself.
_Avoid_: Commission, platform fee, cut

**Net amount**:
What the **Recipient** of a **Transfer** actually receives, after fees.
_Avoid_: Payout amount, received amount

**Relay balance**:
The funds a **Relay project** has collected through **Charges**. They are held per **Provider** and currency, and split into available, pending and reserved.
_Avoid_: Wallet, account balance

**Reversal**:
The undoing of a succeeded **Payout** or **Transfer**, pulling the money back from the **Recipient**.
_Avoid_: Refund, clawback, cancellation

### Hearing back

**Event**:
Payonify's signed notice that something happened to one object, such as a **Charge** succeeding. It is the only source of the final outcome of a money-moving call.
_Avoid_: Webhook, notification, callback

**Signing secret**:
The **Project**'s `whsec_…` secret. Payonify signs every **Webhook** with it, and the whole string, prefix included, is the HMAC key.
_Avoid_: webhook key, endpoint secret, signature key

**Signature**:
The `Payonify-Signature` header of a **Webhook**: `t` (Unix nanoseconds) and one or more `v1` (hex HMAC-SHA256 of `t + "." + raw body`). A **Webhook** is genuine when any `v1` matches and `t` is within the tolerance of now, in either direction.
_Avoid_: hash, HMAC header

**Webhook**:
The HTTP delivery of an **Event** to the **Project**'s webhook URL.
_Avoid_: Event, hook, callback

## Open questions

- Can one **Checkout session** produce more than one **Charge**? A session can report failed and then succeeded, which suggests a retry, but it has only one `charge_reference`. Modelled as one to one until test mode shows otherwise.
