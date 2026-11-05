# Loyalty points earned at checkout

**Request:** When a member checks out they earn base points for the purchase, plus bonus points if a campaign is running. Each partner program has its own points currency. Credit the points to the member.

Points are created by the program, so they come from `@world`. The point counts are numbers computed outside, added in `vars`, and turned into a monetary with `[$points_asset $total_points]`. Points have no decimals: use an asset without `/N`.
