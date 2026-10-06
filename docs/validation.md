# Validation

Before we begin building, we need to answer our open questions and validate our assumptions.

## Assumptions

### 1. Target companies spend enough on paid advertising for attribution to matter.

_If this product costs $150 per month, does the customer’s advertising problem cost them substantially more than $150 per month?_

**Evidence**

- Kevin Davis from Pineapple Carpet Cleaning was considering increasing his advertising spend to create enough demand to justify hiring another technician. We still need to learn his current advertising spend and the financial value of making this decision confidently.

### 2. Target companies cannot reliably connect ad spend to booked jobs and revenue.

_This is the core problem: companies need to know which advertising produces real business, not just leads or clicks._

**Evidence**

- Kevin Davis from Pineapple Carpet Cleaning was fighting with Zapier to figure out how many leads came from his Facebook ads.
- Kevin could not determine whether increasing his advertising spend would generate enough booked jobs to support another technician because he could not measure his return on ad spend.
- In a [Jobber Community discussion](https://community.getjobber.com/discussions/marketing-forum/utm-tracking--google-analytics-tracking/1934), one user was unable to connect Jobber's UTM tracking with the click identifiers used by Google and Facebook ads. A second business owner reported the same attribution problem: their HubSpot-to-Jobber Zapier workflow transferred contact details but lost the attribution data, forcing them to reconcile it manually.
- A third user returned to the discussion months later to ask whether anyone had found a way to attach the Google click identifier to client records, suggesting the problem remained unresolved.

### 3. Poor attribution causes costly decisions.

_The problem must lead to wasted spending, missed opportunities, or other meaningful consequences._

**Evidence**

- Kevin's inability to measure return on ad spend left him unable to confidently decide whether to increase advertising and hire another technician. Poor attribution was blocking both a growth investment and a hiring decision.

### 4. Target companies actively use workarounds or pay for imperfect solutions.

_Existing effort or spending is stronger evidence of demand than simply saying the problem is frustrating._

**Evidence**

- Kevin was paying $15 per month for Zapier and tried to use it to assemble the data himself, but the setup was too complex.
- Participants in the Jobber Community discussion described using Zapier with manual data reconciliation, switching to Make.com, and building custom Jobber and Retool integrations.

### 5. Existing products leave a meaningful gap for a specific customer segment.

_A new product is only useful if current CRMs, reporting tools, agencies, and manual processes do not solve the problem well enough._

**Evidence**

- Kevin uses Square as his CRM and finds Jobber too complicated.
- The [Jobber Community discussion](https://community.getjobber.com/discussions/marketing-forum/utm-tracking--google-analytics-tracking/1934) shows multiple users struggling to preserve advertising attribution through Jobber. The accepted answer proposes a server-side system involving the Jobber API, Google Ads API, Facebook Conversions API, Google Analytics Data API, server-side Google Tag Manager, and additional infrastructure such as Stape or Google Cloud Platform. That may be technically feasible, but it is not an accessible setup for a typical home-service business owner.
- One participant said Jobber support could only point them to help articles and did not understand the attribution problem. Another offered access to a custom-built integration, reinforcing that available solutions require specialist knowledge.
- This is strong qualitative evidence of a product gap, but the small number of participants does not establish how widespread the problem is.

### 6. The target segment can be clearly identified and reached.

_We need to know exactly who has the problem and have a practical way to find and contact them._

**Evidence**

-

### 7. Customers will pay a price that can support the business.

_Interest is not enough; customers must pay enough to cover the cost of building, selling, and supporting the product._

**Evidence**

- Kevin was already paying $15 per month for Zapier in an attempt to solve the problem.
- This shows some willingness to pay, but does not yet validate a $150-per-month price.

### 8. The required CRM and advertising data can be integrated reliably.

_The product depends on accessing and accurately matching advertising, lead, job, and revenue data._

**Evidence**

- The accepted answer in the Jobber Community discussion describes a plausible integration path using Jobber and advertising-platform APIs, click identifiers, and server-side events.
- The proposed architecture is complex and remains unverified. We still need to confirm API access, required Jobber plan levels, identifier storage, revenue matching, reliability, and advertising-platform requirements with a working prototype.

### 9. Tracking alone provides enough value for the first version.

_This determines whether the initial product can stay focused on attribution or must also create and manage campaigns._

**Evidence**

-

### 10. We can acquire customers through at least one repeatable channel.

_The business needs a reliable and affordable way to turn outreach, partnerships, or marketplace exposure into customers._

**Evidence**

-

## Open Questions

### Which customer segment should we start with?

**Options considered:**  
**What we learned:**  
**Decision:**

### Which CRM or platform should we integrate with first?

**Options considered**

- Square
- Jobber

**What we learned:** Kevin uses Square, but does not know how common it is in the industry. He finds Jobber too complicated. A Jobber Community discussion provides direct evidence that several Jobber users are actively trying to connect ad-click data to client and job records, and that current workarounds involve manual reconciliation or custom integrations. Jobber therefore has clearer external evidence of the attribution problem, but we still need to compare platform adoption in the target segment and verify API and data access.
**Decision:**

### Should we offer tracking only, or campaign creation and tracking?

**What customers need:**  
**Decision:**

### How will we find our first customers?

**Channels to test:**  
**What we learned:**  
**Decision:**

### Is the product technically feasible?

**Data and integrations required:**  
**Main risks:**  
**Simplest test:**  
**Conclusion:**

## Customer Interviews

### Interview: Kevin Davis / Pineapple Carpet Cleaning

**Date:**
**Industry and company size:** Carpet cleaning; company size still needed
**CRM:** Square
**Advertising channels and monthly spend:** Facebook; monthly spend still needed
**How we found them:**

**How do they currently track leads, jobs, and revenue from ads?**

Kevin tried to connect the data with Zapier, but found the setup too complex to use successfully.

**Tell me about the last advertising decision they made without having the information they needed. What happened?**

Kevin was considering hiring another technician but was unsure whether there would be enough demand to cover the additional employee's cost. He wanted to know whether increasing advertising spend would generate enough additional jobs, but could not answer that without measuring return on ad spend.

**Where is their lead-source, booking, and revenue information stored? Can those systems export or share the data?**

Square is his CRM. The other systems and their data-access options still need to be identified.

**What tools or competitors do they use now, and what is difficult or missing?**

Kevin uses Square and was paying for Zapier. Zapier was too complex to configure for this use case. He finds Jobber too complicated.

**How often does the problem happen, and what does it cost them?**

The problem affected an advertising and hiring decision. Its frequency and financial cost still need to be quantified.

**What have they already tried or paid for?**

Kevin paid $15 per month for Zapier and tried to build the attribution workflow himself.

**Would attribution alone solve enough of the problem, or would the product also need to create and manage campaigns?**

Still needs to be answered.

**Where do they learn about and purchase business software? Who do they trust for recommendations?**

Still needs to be answered.

**If we solved the problem they described, would they test a paid pilot? What would need to be true for them to say yes?**

Still needs to be answered.

**Strongest evidence for the idea:** Kevin tried and paid for a workaround because missing attribution data was blocking a concrete growth and hiring decision.

**Strongest evidence against the idea:** We do not yet know how common this problem is, whether Square is common in the target segment, or whether Kevin would pay the proposed price.

**Follow-up:** Ask about current monthly advertising spend, job and revenue volume, company size, the systems containing lead-source and revenue data, how often attribution affects a decision, the value of resolving it, and willingness to begin a paid pilot. Capture the Reddit discussion link and assess whether its participants match the target segment.

### Interview: [Name / Company]

**Date:**  
**Industry and company size:**  
**CRM:**  
**Advertising channels and monthly spend:**  
**How we found them:**

**How do they currently track leads, jobs, and revenue from ads?**

**Tell me about the last advertising decision they made without having the information they needed. What happened?**

**Where is their lead-source, booking, and revenue information stored? Can those systems export or share the data?**

**What tools or competitors do they use now, and what is difficult or missing?**

**How often does the problem happen, and what does it cost them?**

**What have they already tried or paid for?**

**Would attribution alone solve enough of the problem, or would the product also need to create and manage campaigns?**

**Where do they learn about and purchase business software? Who do they trust for recommendations?**

**If we solved the problem they described, would they test a paid pilot? What would need to be true for them to say yes?**

**Strongest evidence for the idea:**

**Strongest evidence against the idea:**

**Follow-up:**

## Go / No-Go Decision

**Decision:** Go / Keep researching / Change direction / Stop

**Why:**

**What we still need to learn:**

**Next step:**

## Mithril reporting provider checks

Reporting reads paid Facebook/Instagram Instant Form submissions and Square payment/customer evidence. It reads Meta Insights spend only; it does not send conversion events or enable live tracking.

The existing Meta Login for Business configuration must grant `leads_retrieval`, `ads_management`, `ads_read`, `pages_show_list`, `pages_read_engagement`, and `pages_manage_ads` as applicable to the selected account and Page. Confirm the user has Page/ad-account access and any required Leads Access Manager assignment. The callback obtains Page tokens using the extended user grant and stores them inside the existing encrypted credential. Account selection preserves those Page grants when it provisions the system-user token. A missing/failed Page grant does not invalidate dataset setup; reporting must remain unavailable until access is granted through reconnection. Never print tokens or raw lead/customer responses during validation.

Official references: [Meta lead retrieval](https://developers.facebook.com/documentation/ads-commerce/marketing-api/guides/lead-ads/retrieving), [Page token lifetime](https://developers.facebook.com/documentation/facebook-login/guides/access-tokens/get-long-lived), [daily ad Insights](https://developers.facebook.com/documentation/ads-commerce/marketing-api/reference/ad-account/insights), and [Square payment history](https://developer.squareup.com/reference/square/payments-api/list-payments).

Before claiming live reconciliation, use an authorized populated account to compare:

- Paid lead IDs and submission dates against Meta lead downloads; verify organic/test exclusion and every page.
- Spend for the same lead-form ads and account-local dates against Ads Manager, including ads with no leads. Current creative association alone does not prove historical form association.
- Sample matched customers against Square, checking earlier payments, deposits/balances, gross `total_money` including tips, and exact versus uncertain payment timing.
- Account timezone/currency, all Square locations, and direct contact rechecks after a customer's email/phone is removed.

The currently accessible Meta test account has no lead-generating ads. Empty-account responses are not evidence that populated matching, historical ad classification, or Ads Manager totals reconcile. These live checks remain pending. No live events, account configuration changes, or pilot activation are part of this verification.
