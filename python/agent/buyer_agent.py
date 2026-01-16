from typing import Optional, List, Dict


class BuyerAgent:
    def __init__(self, node_id: str):
        self.node_id = node_id
        self.bid_history: List[Dict] = []
        self.win_count = 0
        self.total_surplus = 0.0

    def generate_bid(self, context: Dict) -> Dict:
        """
        Main entry point - generate a bid based on context
        """
        # Check if have tasks
        if not context.get("tasks"):
            return {
                "should_bid": False,
                "value": 0,
                "quantity": 0,
                "bid_type": "buy",
                "reasoning": "No tasks to execute",
            }

        task = context["tasks"][0]
        resources = context["resources"]
        market_history = context.get("market_history", [])

        # Basic market reference price from recent history or task budget.
        if market_history:
            ref_price = sum(market_history[-5:]) / min(len(market_history), 5)
        else:
            ref_price = task["max_budget"] * 0.6

        # Priority multiplier
        priority = task.get("priority", "normal").lower()
        if priority == "critical":
            mult = 1.0
        elif priority == "high":
            mult = 0.8
        else:
            mult = 0.6

        # Token/battery adjustments
        token_balance = resources.get("token_balance", 100.0)
        battery = resources.get("battery_level", 100.0)

        if token_balance < 30:
            mult *= 0.8  # more conservative when low on tokens
        if battery < 30:
            mult *= 0.9  # slightly reduce bid when battery is low

        bid_value = ref_price * mult

        # Clamp to [ref_price*0.3, max_budget]
        min_bid = ref_price * 0.3
        max_bid = task["max_budget"]
        bid_value = max(min_bid, min(bid_value, max_bid))

        reasoning = (
            f"Heuristic bid based on priority={priority}, "
            f"ref_price={ref_price:.2f}, tokens={token_balance:.1f}, battery={battery:.1f}."
        )

        result = {
            "value": float(bid_value),
            "quantity": float(task["gpu_needed"]),
            "bid_type": "buy",
            "reasoning": reasoning,
            "should_bid": True,
        }

        self.bid_history.append(result)
        return result

    def update_with_result(self, outcome: Dict):
        """
        Learn from auction outcome
        """
        if outcome.get("won_auction", False):
            self.win_count += 1
            self.total_surplus += outcome.get("surplus", 0)

            print(f"[{self.node_id}] WON! Surplus: ${outcome.get('surplus', 0):.2f}")
        else:
            print(f"[{self.node_id}] Lost this round")

    def get_state(self) -> Dict:
        """
        Return current agent state for debugging
        """
        return {
            "total_bids": len(self.bid_history),
            "wins": self.win_count,
            "average_surplus": self.total_surplus / max(self.win_count, 1),
            "current_tokens": 0,  # Will be updated by Go node
        }
