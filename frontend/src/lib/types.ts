export interface FlipResult {
  TypeID: number;
  TypeName: string;
  Volume: number;
  IsContraband?: boolean;
  IskPerM3?: number;
  BuyPrice: number;
  BestAskPrice?: number;
  BestAskQty?: number;
  BuyStation: string;
  BuySystemName: string;
  BuySystemID: number;
  BuyRegionID?: number;
  BuyRegionName?: string;
  BuyLocationID?: number;
  SellPrice: number;
  BestBidPrice?: number;
  BestBidQty?: number;
  SellStation: string;
  SellSystemName: string;
  SellSystemID: number;
  SellRegionID?: number;
  SellRegionName?: string;
  SellLocationID?: number;
  ProfitPerUnit: number;
  MarginPercent: number;
  UnitsToBuy: number;
  BuyOrderRemain: number;
  SellOrderRemain: number;
  TotalProfit: number;
  ProfitPerJump: number;
  BuyJumps: number;
  SellJumps: number;
  TotalJumps: number;
  DailyVolume: number;
  Velocity: number;
  PriceTrend: number;
  S2BPerDay?: number;
  BfSPerDay?: number;
  S2BBfSRatio?: number;
  RealMarginPercent?: number;
  HistoryAvailable?: boolean;
  BuyCompetitors: number;
  SellCompetitors: number;
  DailyProfit: number;
  /** Expected fill prices from execution plan (order book depth) */
  ExpectedBuyPrice?: number;
  ExpectedSellPrice?: number;
  ExpectedProfit?: number;
  RealProfit?: number;
  FilledQty?: number;
  CanFill?: boolean;
  ExecutionQuote?: ExecutionQuote;
  SlippageBuyPct?: number;
  SlippageSellPct?: number;
  FillTimeDays?: number;
  LiquidityScore?: number;
  LiquidityLabel?: string;
  BacktestDays?: number;
  BacktestFillRate?: number;
  BacktestMedianVol?: number;
  CharacterAssets?: number;
  CharacterBuyOrders?: number;
  CharacterSellOrders?: number;
  RouteSafetyMultiplier?: number;
  RouteSafetyDanger?: "green" | "yellow" | "red" | string;
  RouteSafetyKills?: number;
  RouteSafetyISK?: number;
  // Regional day-trader enrichments (for EveGuru-style regional view in ScanResultsTable)
  DaySecurity?: number;
  DaySourceUnits?: number;
  DayTargetDemandPerDay?: number;
  DayTargetSupplyUnits?: number;
  DayTargetDOS?: number;
  DayAssets?: number;
  DayActiveOrders?: number;
  DaySourceAvgPrice?: number;
  DayTargetNowPrice?: number;
  DayTargetPeriodPrice?: number;
  DayNowProfit?: number;
  DayPeriodProfit?: number;
  DayROINow?: number;
  DayROIPeriod?: number;
  DayCapitalRequired?: number;
  DayShippingCost?: number;
  DayCategoryID?: number;
  DayGroupID?: number;
  DayGroupName?: string;
  /** ISK profit per m³ of cargo per jump — efficiency metric for haulers */
  DayIskPerM3Jump?: number;
  /** Composite 0-100 trade score (ROI 35% + Demand 25% + DOS 20% + Margin 20%) */
  DayTradeScore?: number;
  /** Last N daily average prices for the target region (spark-line chart) */
  DayPriceHistory?: number[];
  /** Lowest sell order price at the destination — populated in sell-order mode */
  DayTargetLowestSell?: number;
  DayDiagnosticRejected?: boolean;
  DayDiagnosticReason?: string;
  DayDiagnosticDetails?: string[];
  DayMarketDataStatus?: string;
}

export interface FlipBacktestTrade {
  type_id: number;
  type_name: string;
  entry_date: string;
  exit_date: string;
  status: "closed" | "open" | string;
  quantity: number;
  requested_quantity?: number;
  buy_price: number;
  sell_price: number;
  buy_cost: number;
  sell_revenue: number;
  pnl: number;
  roi_percent: number;
  fillable: boolean;
  fill_percent?: number;
  fill_source?: string;
  fill_reason?: string;
  source_volume?: number;
  target_volume: number;
  buy_snapshot_id?: number;
  sell_snapshot_id?: number;
  snapshot_age_seconds?: number;
  route_time_minutes?: number;
  route_jumps?: number;
  cargo_trips?: number;
  route_safety_multiplier?: number;
  route_danger?: "green" | "yellow" | "red" | string;
  route_kills?: number;
}

export interface FlipBacktestItemSummary {
  type_id: number;
  type_name: string;
  trades: number;
  closed_trades: number;
  open_trades: number;
  total_pnl: number;
  realized_pnl: number;
  mtm_pnl: number;
  win_rate: number;
  avg_roi: number;
  fill_rate: number;
}

export interface FlipBacktestEquityPoint {
  date: string;
  equity: number;
  realized: number;
  drawdown: number;
  day_pnl: number;
  day_trades: number;
  total_trades: number;
}

export interface FlipBacktestSummary {
  rows_tested: number;
  trades: number;
  closed_trades: number;
  open_trades: number;
  total_pnl: number;
  realized_pnl: number;
  mtm_pnl: number;
  win_rate: number;
  avg_roi: number;
  max_drawdown_isk: number;
  max_drawdown_pct: number;
  best_trade_pnl: number;
  worst_trade_pnl: number;
  backtest_days: number;
  hold_days: number;
  strategy_mode?: "hold" | "instant_flip" | string;
  travel_cooldown_days?: number;
  cooldown_minutes?: number;
  cooldown_mode?: "manual" | "route_time" | string;
  data_source?: "recorded_orderbook" | string;
  orderbook_max_age_minutes?: number;
  avg_route_time_minutes?: number;
  max_route_time_minutes?: number;
  route_safety_mode?: "manual" | "auto" | string;
  avg_route_safety_multiplier?: number;
  max_route_safety_multiplier?: number;
}

export interface FlipBacktestAssumptions {
  strategy_mode: string;
  price_model: string;
  data_source: string;
  quantity_mode: string;
  volume_fill_fraction: number;
  partial_fill_behavior: string;
  buy_price_basis: string;
  sell_price_basis: string;
  fill_model: string;
  cooldown_model: string;
  fee_model: string;
  includes_open_mtm: boolean;
  uses_recorded_orderbook: boolean;
  uses_vwap_depth: boolean;
  uses_daily_history: boolean;
  orderbook_max_age_minutes?: number;
}

export interface FlipBacktestDiagnostics {
  rows_tested: number;
  candidate_entries: number;
  executed_trades: number;
  full_fills: number;
  partial_fills: number;
  unfilled_trades: number;
  skipped_missing_price: number;
  skipped_no_quantity: number;
  skipped_unfillable: number;
  skipped_below_roi: number;
  skipped_no_pair: number;
  replay_source_books?: number;
  replay_target_books?: number;
  replay_paired_books?: number;
  replay_errors?: number;
  requested_quantity: number;
  executed_quantity: number;
  avg_fill_percent: number;
  executable_fill_percent: number;
  avg_roi: number;
  best_roi: number;
  worst_roi: number;
  profit_per_trade_isk: number;
  avg_capital_isk: number;
  capital_turnover_isk: number;
  estimated_isk_per_hour?: number;
}

export interface FlipBacktestResult {
  summary: FlipBacktestSummary;
  items: FlipBacktestItemSummary[];
  ledger: FlipBacktestTrade[];
  equity: FlipBacktestEquityPoint[];
  assumptions: FlipBacktestAssumptions;
  diagnostics: FlipBacktestDiagnostics;
  warnings?: string[];
}

export interface OrderBookCoverageRow {
  type_id: number;
  type_name: string;
  status:
    | "ready"
    | "missing_source"
    | "missing_target"
    | "no_pairs"
    | "invalid_scope"
    | "query_error"
    | string;
  reason: string;
  source_books: number;
  target_books: number;
  paired_books: number;
  source_depth: number;
  target_depth: number;
  source_levels: number;
  target_levels: number;
  oldest_capture: string;
  newest_capture: string;
}

export interface OrderBookCoverageSummary {
  rows_tested: number;
  rows_ready: number;
  rows_missing_source: number;
  rows_missing_target: number;
  rows_no_pairs: number;
  rows_invalid_scope: number;
  source_books: number;
  target_books: number;
  paired_books: number;
  source_depth: number;
  target_depth: number;
  ready_percent: number;
  oldest_capture: string;
  newest_capture: string;
  backtest_days: number;
  max_age_minutes: number;
}

export interface OrderBookCoverageResult {
  summary: OrderBookCoverageSummary;
  rows: OrderBookCoverageRow[];
  warnings?: string[];
}

export interface OrderBookStatsType {
  type_id: number;
  snapshot_count: number;
  level_count: number;
  volume_remain: number;
}

export interface OrderBookStatsLocation {
  location_id: number;
  snapshot_count: number;
  level_count: number;
  volume_remain: number;
}

export interface OrderBookStats {
  snapshot_count: number;
  level_count: number;
  unique_type_count: number;
  unique_location_count: number;
  total_volume_remain: number;
  approx_bytes: number;
  oldest_captured_at: string;
  newest_captured_at: string;
  top_types: OrderBookStatsType[];
  top_locations: OrderBookStatsLocation[];
}

export interface OrderBookRecordingSettings {
  enabled: boolean;
  retention_days: number;
  /** How many types the archive considers worth keeping. Zero means it is on but storing nothing. */
  tracked_type_count: number;
}

export interface OrderBookCleanupPlan {
  keep_days: number;
  cutoff: string;
  dry_run: boolean;
  vacuum: boolean;
  snapshots_deleted: number;
  levels_deleted: number;
  oldest_remaining: string;
  newest_remaining: string;
}

/**
 * What a Fuzzwork backfill did, or would do.
 *
 * Mirrors `fuzzworkImportResult` in internal/api/fuzzwork_import.go field for
 * field. `stored` is counted from the table rather than from calls that
 * returned no error, because the recorder succeeds when it decides not to
 * write -- so `fetched` and `stored` legitimately disagree and both are shown.
 */
export interface FuzzworkImportResult {
  region_id: number;
  interest_types: number;
  planned: number;
  fetched: number;
  stored: number;
  skipped: number;
  failed: number;
  orders_kept: number;
  oldest_capture?: string;
  newest_capture?: string;
  /** What a non-dry run would transfer. Stated before it is spent. */
  estimated_bytes: number;
  warnings?: string[];
}

export type PaperTradeStatus =
  | "planned"
  | "bought"
  | "hauled"
  | "listed"
  | "sold"
  | "reconciled"
  | "cancelled";

export interface PaperTrade {
  id: number;
  user_id: string;
  status: PaperTradeStatus | string;
  type_id: number;
  type_name: string;
  planned_quantity: number;
  actual_quantity: number;
  planned_buy_price: number;
  planned_sell_price: number;
  actual_buy_price: number;
  actual_sell_price: number;
  planned_profit_isk: number;
  planned_roi_percent: number;
  fees_isk: number;
  hauling_cost_isk: number;
  buy_station: string;
  sell_station: string;
  buy_system_name: string;
  sell_system_name: string;
  buy_system_id: number;
  sell_system_id: number;
  buy_region_id: number;
  sell_region_id: number;
  buy_location_id: number;
  sell_location_id: number;
  volume_m3: number;
  notes: string;
  source: string;
  created_at: string;
  updated_at: string;
  closed_at: string;
  expected_profit_isk: number;
  realized_profit_isk: number;
  capital_isk: number;
  roi_percent: number;
}

export type PaperTradeCreatePayload = Partial<
  Pick<
    PaperTrade,
    | "status"
    | "type_id"
    | "type_name"
    | "planned_quantity"
    | "actual_quantity"
    | "planned_buy_price"
    | "planned_sell_price"
    | "actual_buy_price"
    | "actual_sell_price"
    | "planned_profit_isk"
    | "planned_roi_percent"
    | "fees_isk"
    | "hauling_cost_isk"
    | "buy_station"
    | "sell_station"
    | "buy_system_name"
    | "sell_system_name"
    | "buy_system_id"
    | "sell_system_id"
    | "buy_region_id"
    | "sell_region_id"
    | "buy_location_id"
    | "sell_location_id"
    | "volume_m3"
    | "notes"
    | "source"
  >
> & {
  type_id: number;
  type_name: string;
  planned_quantity: number;
};

export type PaperTradePatch = Partial<
  Pick<
    PaperTrade,
    | "status"
    | "planned_quantity"
    | "actual_quantity"
    | "planned_buy_price"
    | "planned_sell_price"
    | "actual_buy_price"
    | "actual_sell_price"
    | "planned_profit_isk"
    | "planned_roi_percent"
    | "fees_isk"
    | "hauling_cost_isk"
    | "notes"
  >
>;

export interface PaperTradeReconcilePatch {
  status?: PaperTradeStatus | string;
  actual_quantity?: number;
  actual_buy_price?: number;
  actual_sell_price?: number;
}

export interface PaperTradeReconcileRow {
  trade_id: number;
  suggested_status: PaperTradeStatus | string;
  confidence: "high" | "medium" | "low" | "none" | string;
  reason: string;
  matched_buy_qty: number;
  matched_sell_qty: number;
  avg_buy_price: number;
  avg_sell_price: number;
  open_buy_qty: number;
  open_sell_qty: number;
  asset_qty: number;
  buy_location_asset_qty: number;
  sell_location_asset_qty: number;
  suggested_patch?: PaperTradeReconcilePatch | null;
}

export interface PaperTradeReconcileSummary {
  trades_checked: number;
  matched: number;
  high_confidence: number;
  medium_confidence: number;
  low_confidence: number;
  characters: number;
  transactions: number;
  orders: number;
  assets: number;
}

export interface PaperTradeReconcileResponse {
  ok: boolean;
  summary: PaperTradeReconcileSummary;
  rows: PaperTradeReconcileRow[];
  warnings?: string[];
}

export type TradingEdgeLabelCode =
  | "good_edge"
  | "needs_bigger_margin"
  | "do_not_trade"
  | "watch"
  | "insufficient_data"
  | string;

export interface TradingEdgeRow {
  key: string;
  label: string;
  scope: "item" | "category" | "station" | "overall" | string;
  trades: number;
  closed_trades: number;
  win_rate: number;
  expected_isk: number;
  realized_isk: number;
  delta_isk: number;
  reality_ratio: number;
  avg_roi: number;
  avg_hold_days: number;
  avg_quantity: number;
  avg_capital_isk: number;
  max_recommended_qty: number;
  min_net_roi_pct: number;
  max_exposure_isk: number;
  label_code: TradingEdgeLabelCode;
  confidence: number;
  advice: string;
  reasons: string[];
}

export interface TradingEdgeLossBucket {
  key: string;
  label: string;
  isk: number;
  trades: number;
  share_pct: number;
}

export interface TradingEdgePreset {
  id: string;
  name: string;
  description: string;
  min_net_roi_pct: number;
  max_exposure_isk: number;
  max_quantity: number;
  preferred_scopes: string[];
  avoid_scopes: string[];
}

export interface TradingEdgeRecommendation {
  type_id: number;
  type_name: string;
  source: string;
  label_code: TradingEdgeLabelCode;
  confidence: number;
  advice: string;
  reasons: string[];
  win_rate: number;
  reality_ratio: number;
  avg_roi: number;
  min_net_roi_pct: number;
  max_recommended_qty: number;
  max_exposure_isk: number;
  sample_trades: number;
}

export interface TradingEdgeSummary {
  ok: boolean;
  enabled: boolean;
  sample_size: number;
  closed_trades: number;
  reconciled: number;
  expected_isk: number;
  realized_isk: number;
  delta_isk: number;
  win_rate: number;
  reality_ratio: number;
  items: TradingEdgeRow[];
  categories: TradingEdgeRow[];
  stations: TradingEdgeRow[];
  loss_buckets: TradingEdgeLossBucket[];
  presets: TradingEdgePreset[];
  recommendation?: TradingEdgeRecommendation;
  warnings?: string[];
}

export interface RegionalDayTradeItem {
  type_id: number;
  type_name: string;
  is_contraband?: boolean;
  source_system_id: number;
  source_system_name: string;
  source_station_name: string;
  source_location_id: number;
  source_region_id: number;
  source_region_name: string;
  target_system_id: number;
  target_system_name: string;
  target_station_name: string;
  target_location_id: number;
  target_region_id: number;
  target_region_name: string;
  purchase_units: number;
  source_units: number;
  target_demand_per_day: number;
  target_supply_units: number;
  target_dos: number;
  assets: number;
  active_orders: number;
  source_avg_price: number;
  target_now_price: number;
  target_period_price: number;
  target_now_profit: number;
  target_period_profit: number;
  roi_now: number;
  roi_period: number;
  capital_required: number;
  item_volume: number;
  shipping_cost: number;
  jumps: number;
  margin_now: number;
  margin_period: number;
  category_id?: number;
  group_id?: number;
  group_name?: string;
  trade_score?: number;
  target_price_history?: number[];
  target_lowest_sell?: number;
  diagnostic_rejected?: boolean;
  diagnostic_reason?: string;
  diagnostic_details?: string[];
  market_data_status?: string;
}

export interface RegionalDayTradeHub {
  source_system_id: number;
  source_system_name: string;
  source_region_id: number;
  source_region_name: string;
  security: number;
  purchase_units: number;
  source_units: number;
  target_demand_per_day: number;
  target_supply_units: number;
  target_dos: number;
  assets: number;
  active_orders: number;
  target_now_profit: number;
  target_period_profit: number;
  capital_required: number;
  shipping_cost: number;
  item_count: number;
  items: RegionalDayTradeItem[];
}

export interface ContractResult {
  ContractID: number;
  Title: string;
  Price: number;
  MarketValue: number;
  Profit: number;
  MarginPercent: number;
  ExpectedProfit?: number;
  ExpectedMarginPercent?: number;
  SellConfidence?: number;
  EstLiquidationDays?: number;
  ConservativeValue?: number;
  CarryCost?: number;
  ExcludedRigValue?: number;
  ExcludedRigQty?: number;
  ExcludedRigRows?: number;
  HasContraband?: boolean;
  ContrabandQty?: number;
  Volume: number;
  StationName: string;
  SystemName?: string;
  RegionName?: string;
  LiquidationSystemName?: string;
  LiquidationRegionName?: string;
  LiquidationJumps?: number;
  ItemCount: number;
  Jumps: number;
  ProfitPerJump: number;
}

export interface ContractItem {
  type_id: number;
  type_name: string;
  quantity: number;
  is_included: boolean;
  is_blueprint_copy: boolean;
  group_id?: number;
  group_name?: string;
  category_id?: number;
  is_ship?: boolean;
  is_rig?: boolean;
  is_contraband?: boolean;
  record_id: number;
  item_id: number;
  material_efficiency?: number;
  time_efficiency?: number;
  runs?: number;
  flag?: number; // Item location flag (46-53 = fitted rigs, 0/1/5 = cargo/hangar)
  singleton?: boolean; // True for fitted items
  damage?: number; // Damage level 0.0-1.0 (0.1 = 10% damaged)
}

export interface ContractDetails {
  contract_id: number;
  items: ContractItem[];
}

export type NdjsonContractMessage =
  | { type: "progress"; message: string }
  | {
      type: "result";
      data: ContractResult[];
      count: number;
      cache_meta?: StationCacheMeta;
    }
  | { type: "error"; message: string };

export interface RouteHop {
  SystemName: string;
  StationName: string;
  SystemID: number;
  EmptyJumps?: number;
  DestSystemName: string;
  DestStationName?: string;
  DestSystemID: number;
  TypeName: string;
  TypeID: number;
  BuyPrice: number;
  SellPrice: number;
  Units: number;
  Profit: number;
  Jumps: number;
  RegionID?: number;
  VolumeM3?: number;
  CargoM3?: number;
  CargoTrips?: number;
  ExecutionMinutes?: number;
  ProfitPerHour?: number;
  DailyVolume?: number;
  FillTimeDays?: number;
  LiquidityScore?: number;
  LiquidityLabel?: string;
}

export interface RouteResult {
  Hops: RouteHop[];
  TotalProfit: number;
  TotalJumps: number;
  ProfitPerJump: number;
  HopCount: number;
  TargetSystemName?: string;
  TargetJumps?: number;
  CargoM3?: number;
  CargoTrips?: number;
  ExecutionMinutes?: number;
  ProfitPerHour?: number;
  FillTimeDays?: number;
  LiquidityScore?: number;
  LiquidityLabel?: string;
  HaulingRiskKnown?: boolean;
  HaulingDanger?: "green" | "yellow" | "red" | string;
  HaulingKills?: number;
  HaulingISK?: number;
  HaulingRiskScore?: number;
  HaulingSafetyMultiplier?: number;
  CargoValueISK?: number;
  CourierCollateralISK?: number;
  CourierRewardFloorISK?: number;
  CourierRewardPerJumpISK?: number;
  CourierProfitAfterRewardISK?: number;
  CourierRiskPremiumPercent?: number;
  CourierViable?: boolean;
}

export type NdjsonRouteMessage =
  | { type: "progress"; message: string }
  | { type: "result"; data: RouteResult[]; count: number }
  | { type: "error"; message: string };

export interface WatchlistItem {
  type_id: number;
  type_name: string;
  added_at: string;
  alert_min_margin: number;
  alert_enabled?: boolean;
  alert_metric?:
    | "margin_percent"
    | "total_profit"
    | "profit_per_unit"
    | "daily_volume";
  alert_threshold?: number;
}

// --- Stockpile / Warehouse Manager ---

export type StockpileSource = "character" | "corporation";

export interface StockpileItem {
  type_id: number;
  type_name: string;
  threshold_qty: number;
  created_at?: string;
  // Optional SDE enrichment attached by the backend on GET/POST/PUT responses.
  group_id?: number;
  group_name?: string;
  category_id?: number;
  category_name?: string;
}

export interface Stockpile {
  id: number;
  name: string;
  source: StockpileSource;
  source_character_id?: number;
  source_corporation_id?: number;
  station_id: number;
  station_name?: string;
  created_at: string;
  updated_at: string;
  items?: StockpileItem[];
}

export interface StockpileScanRow {
  type_id: number;
  type_name: string;
  threshold_qty: number;
  current_qty: number;
  shortfall: number;
  group_id?: number;
  group_name?: string;
  category_id?: number;
  category_name?: string;
  unit_price?: number;
  on_hand_value?: number;
  refill_cost?: number;
}

export interface StockpileScanSummary {
  total_inventory_value: number;
  total_refill_cost: number;
  total_threshold_value: number;
  rows_short: number;
  row_count: number;
  refill_by_group?: Record<string, number>;
  inventory_by_group?: Record<string, number>;
  price_source_label?: string;
  pricing_failed?: boolean;
}

export interface StockpileScanResult {
  stockpile_id: number;
  station_id: number;
  station_name?: string;
  items: StockpileScanRow[];
  summary: StockpileScanSummary;
  warnings?: string[];
}

// --- Assets → Positions (internal/api/positions.go) ---

/** One holding, priced. Mirrors api.PositionRow. */
export interface PositionRow {
  type_id: number;
  type_name: string;
  /** trade | manufacture | orphan | manual */
  source: string;
  qty: number;
  avg_unit_cost: number;
  cost_basis: number;
  oldest_date?: string;
  days_held: number;
  /** 0 when the hub has no sell order for the type. */
  market_price: number;
  market_value: number;
  /** market_value less sell-side broker fee and sales tax. */
  net_proceeds: number;
  unrealized_isk: number;
  unrealized_pct: number;
  listed_qty: number;
  listed_price: number;
  /**
   * Where the holding physically is, biggest pile first. Absent means no asset
   * coverage for this type -- a manual row, or a character whose assets could
   * not be read -- not an empty hangar.
   */
  locations?: PositionLocation[];
  /** The ledger believes in this holding but no readable hangar contains it. */
  phantom?: boolean;
  /** What the FIFO ledger thought you held, when the count was corrected down. */
  ledger_qty?: number;
  /** Quantity and cost basis were rebuilt from what is actually held. */
  reconciled?: boolean;
  /** Units that are assembled ships or aboard one: in use, not stock or a loss. */
  in_use_qty?: number;
  manual_id?: number;
  note?: string;

  // --- Holding rule (per type, see HoldingRule) ---
  /** Unit price at or above which you want to sell. 0 = trades normally. */
  target_price?: number;
  /** Trailing-year percentile the target came from; 0 when hand-typed. */
  target_percentile?: number;
  target_basis?: "percentile" | "manual" | string;
  /** Decided server-side against the same hub price the row is quoted in,
   *  so the UI never re-derives it from a possibly different price. */
  target_met?: boolean;
  /** How far the current price has come toward the target, 0-100. */
  target_progress_pct?: number;
  /** Units held back from trading entirely - the ships you actually fly. */
  reserved_qty?: number;
  /** qty less reserved_qty. Every sell-side figure reads this, not qty. */
  tradeable_qty: number;
  /** The holding rule's note, distinct from `note` (a manual entry's). */
  rule_note?: string;
}

/** One place some of a holding sits. Mirrors api.PositionLocation. */
export interface PositionLocation {
  qty: number;
  location_id: number;
  /** May read "Structure {id}" when a private structure cannot be resolved. */
  location_name: string;
  /** Set when the stack is inside a container rather than loose in the hangar. */
  container_name?: string;
  /** ESI location_flag, with Hangar and fitting slots normalised away. */
  flag?: string;
  character_name?: string;
}

/** Per-type selling constraints. Set on Assets -> Positions; Today only
 *  reflects them. */
export interface HoldingRule {
  type_id: number;
  target_price: number;
  target_percentile: number;
  target_basis: string;
  /** The buy-side mirror of a target: the price above which the order desk
   *  stops advising you to follow the book up. Zero means no ceiling. */
  max_bid_price: number;
  /** This type's buy orders are parked on purpose, whatever their distance
   *  from the best bid. */
  patient_bid: boolean;
  reserved_qty: number;
  note: string;
  updated_at: string;
}

/** An item's typical bid-ask gap, measured from stored order books.
 *  Mirrors engine.SpreadProfile. */
export interface SpreadProfile {
  /** "orderbook" when measured, "none" otherwise. Branch on this: a zero
   *  spread and no evidence are opposite situations. */
  basis: "orderbook" | "none" | string;
  reason?: string;
  samples: number;
  /** Relative to mid, so it compares across items of any price. */
  median_pct: number;
  p75_pct: number;
  oldest_at?: string;
  newest_at?: string;
}

/** One suggested target, from the item's own trailing year. */
export interface HoldingRuleChoice {
  percentile: number;
  price: number;
  label: string;
}

/** Where an item's price sits in its own year. Mirrors
 *  engine.PricePercentiles. */
export interface PricePercentiles {
  basis: "history" | "none" | string;
  reason?: string;
  window_days: number;
  samples: number;
  traded_days: number;
  p10: number;
  p25: number;
  p50: number;
  p75: number;
  p90: number;
  p95: number;
  min: number;
  max: number;
  current: number;
  /** 0 = cheapest it has been all year, 100 = dearest. */
  current_percentile: number;
  avg_daily_volume: number;
  avg_daily_isk: number;
}

/** How often a rise of `rise_pct` followed days priced like today. */
export interface ClimbRung {
  rise_pct: number;
  /** 0-1 */
  hit_rate: number;
  median_days: number;
  mean_days: number;
  miss_return_pct: number;
}

/** Mirrors engine.ClimbProfile. */
export interface ClimbProfile {
  basis: "history" | "none" | string;
  reason?: string;
  horizon_days: number;
  starts: number;
  stretches: number;
  rungs?: ClimbRung[];
}

export interface HoldingRulePercentilesResponse {
  type_id: number;
  region_id: number;
  percentiles: PricePercentiles;
  climb?: ClimbProfile;
  choices: HoldingRuleChoice[];
}

/** One stockpile minimum against what is at its station now. */
export interface PositionStockLevel {
  stockpile_id: number;
  stockpile_name: string;
  type_id: number;
  type_name: string;
  minimum: number;
  current: number;
  short: number;
}

export interface PositionsResponse {
  rows: PositionRow[];
  stock_levels?: PositionStockLevel[];
  pricing_failed: boolean;
  orders_failed: boolean;
  /**
   * At least one hangar could not be read, so an empty `locations` proves
   * nothing. Without this a missing scope and genuinely missing stock look
   * identical.
   */
  assets_failed?: boolean;
  /** Rows withheld as stock the ledger believes in but no hangar holds. */
  phantom_count?: number;
  /** What those rows were contributing to the totals before being withheld. */
  phantom_cost_basis?: number;
  /** Rows kept but corrected downward against your hangars. */
  reconciled_count?: number;
  /** Cost basis removed from the totals by those corrections. */
  reconciled_write_off_isk?: number;
  sales_tax_percent: number;
  broker_fee_percent: number;
  total_cost_basis: number;
  total_market_value: number;
  total_unrealized: number;
  generated_at: string;
}

/** Payload for POST /api/auth/positions. Omit id to create. */
export interface ManualPositionInput {
  id?: number;
  type_id: number;
  type_name?: string;
  quantity: number;
  unit_cost: number;
  target_price?: number;
  acquired_at?: string;
  note?: string;
}

export interface StockpileResolveInput {
  name: string;
  qty: number;
}

export interface StockpileResolveResultItem {
  name: string;
  type_id?: number;
  type_name?: string;
  qty: number;
  unresolved?: boolean;
}

export interface StockpileResolveResult {
  items: StockpileResolveResultItem[];
  warnings?: string[];
}

export interface AlertHistoryEntry {
  id: number;
  watchlist_type_id: number;
  type_name: string;
  alert_metric: string;
  alert_threshold: number;
  current_value: number;
  message: string;
  channels_sent: string[];
  channels_failed?: Record<string, string>;
  sent_at: string;
  scan_id?: number;
}

export interface ScanRecord {
  id: number;
  timestamp: string;
  tab: string;
  system: string;
  count: number;
  top_profit: number;
  total_profit: number;
  duration_ms: number;
  params: Record<string, unknown>;
}

export interface StationTrade {
  TypeID: number;
  TypeName: string;
  Volume: number;
  IsContraband?: boolean;
  CategoryID?: number;
  CategoryName?: string;
  BuyPrice: number;
  SellPrice: number;
  Spread: number;
  MarginPercent: number;
  ProfitPerUnit: number;
  DailyVolume: number;
  BuyOrderCount: number;
  SellOrderCount: number;
  BuyVolume: number;
  SellVolume: number;
  TotalProfit: number;
  DailyProfit?: number;
  TheoreticalDailyProfit?: number;
  RealizableDailyProfit?: number;
  ConfidenceScore?: number;
  ConfidenceLabel?: string;
  HasExecutionEvidence?: boolean;
  ROI: number;
  StationName: string;
  StationID: number;
  SystemID?: number;
  RegionID?: number;
  CharacterAssets?: number;
  CharacterBuyOrders?: number;
  CharacterSellOrders?: number;
  // EVE Guru style metrics
  CapitalRequired: number;
  NowROI: number;
  PeriodROI: number;
  BuyUnitsPerDay: number;
  SellUnitsPerDay: number;
  BvSRatio: number;
  S2BPerDay?: number;
  BfSPerDay?: number;
  S2BBfSRatio?: number;
  RealMarginPercent?: number;
  HistoryAvailable?: boolean;
  DOS: number;
  VWAP: number;
  PVI: number;
  OBDS: number;
  SDS: number;
  CI: number;
  CTS: number;
  /** Regional reference price for the Discount Score — ESI market avg, or SDE base price as fallback. */
  RegionAvg?: number;
  RegionAvgSource?: "esi" | "sde" | "";
  /** Discount Score (0-100) — rating for the patient-buy workflow. */
  DS?: number;
  /** Suggested bid = RegionAvg × user's target %. Derived client-side, not sent by backend. */
  SuggestedBid?: number;
  AvgPrice: number;
  PriceHigh: number;
  PriceLow: number;
  IsExtremePriceFlag: boolean;
  IsHighRiskFlag: boolean;
  /** Expected fill prices from execution plan (order book depth) */
  ExpectedBuyPrice?: number;
  ExpectedSellPrice?: number;
  ExpectedProfit?: number;
  RealProfit?: number;
  /** Per-cycle expected PnL (matches execution-plan popup) */
  ExpectedPnL?: number;
  FilledQty?: number;
  CanFill?: boolean;
  SlippageBuyPct?: number;
  SlippageSellPct?: number;
}

export type NdjsonStationMessage =
  | { type: "progress"; message: string }
  | {
      type: "result";
      data: StationTrade[];
      count: number;
      cache_meta?: StationCacheMeta;
    }
  | { type: "error"; message: string };

export interface StationInfo {
  id: number;
  name: string;
  system_id: number;
  region_id: number;
  is_structure?: boolean;
  /** Type ID of the structure (e.g. 35827 = Sotiyo). Empty/0 for NPC stations
   *  or unresolved structures. */
  type_id?: number;
}

export interface StationsResponse {
  stations: StationInfo[];
  region_id: number;
  system_id: number;
}

export interface SolarSystemInfo {
  id: number;
  name: string;
  security: number;
  region_id: number;
}

// Execution plan (slippage / fill curve)
export interface DepthLevel {
  price: number;
  volume: number;
  cumulative: number;
  volume_filled: number;
}

/** Calibrated market impact params (Amihud illiquidity, σ from history). */
export interface ImpactParams {
  amihud: number;
  sigma: number;
  sigma_sq: number;
  avg_daily_volume: number;
  days_used: number;
  valid: boolean;
}

/** Impact estimate for a quantity: ΔP% (linear/√V) and TWAP slices. */
export interface ImpactEstimate {
  linear_impact_pct: number;
  sqrt_impact_pct: number;
  recommended_impact_pct: number;
  recommended_impact_isk: number;
  optimal_slices: number;
  params: ImpactParams;
}

export interface ExecutionPlanResult {
  best_price: number;
  expected_price: number;
  slippage_percent: number;
  total_cost: number;
  volume_filled: number;
  depth_levels: DepthLevel[];
  total_depth: number;
  can_fill: boolean;
  optimal_slices: number;
  suggested_min_gap: number;
  /** Set when market history available (Kyle's λ, √V, TWAP n*). */
  impact?: ImpactEstimate;
  quote?: ExecutionQuote;
}

export type ExecutionQuoteDecision = "SAFE" | "CHANGED" | "DANGER" | string;

export interface ExecutionQuoteCacheInfo {
  buy_age_seconds?: number;
  sell_age_seconds?: number;
  buy_ttl_seconds?: number;
  sell_ttl_seconds?: number;
  stale: boolean;
}

export interface ExecutionQuoteSide {
  region_id?: number;
  system_id?: number;
  location_id?: number;
  vwap: number;
  best_price: number;
  gross_isk: number;
  fee_isk: number;
  filled_qty: number;
  can_fill: boolean;
  total_depth: number;
  slippage_percent: number;
  plan: ExecutionPlanResult;
}

export interface ExecutionQuote {
  type_id: number;
  requested_qty: number;
  fill_qty: number;
  partial_reason?: string;
  buy_vwap: number;
  sell_vwap: number;
  buy_gross: number;
  sell_gross: number;
  buy_fees: number;
  sell_fees: number;
  total_fees: number;
  shipping_cost: number;
  shipping_jumps: number;
  shipping_cost_per_m3_jump: number;
  packaged_volume_m3: number;
  filled_volume_m3: number;
  net_profit: number;
  profit_per_unit: number;
  roi_percent: number;
  decision: ExecutionQuoteDecision;
  warnings?: string[];
  cache?: ExecutionQuoteCacheInfo;
  buy: ExecutionQuoteSide;
  sell: ExecutionQuoteSide;
}

export type ExecutionRevalidationStatus = "SAFE" | "CHANGED" | "DANGER";

export interface ExecutionRevalidationRow {
  key: string;
  row: FlipResult;
  quote?: ExecutionQuote;
  status: ExecutionRevalidationStatus;
  oldQty: number;
  nowQty: number;
  oldBuy: number;
  nowBuy: number;
  oldSell: number;
  nowSell: number;
  oldProfit: number;
  nowProfit: number;
  deltaProfit: number;
  qtyChanged: boolean;
  avoid: boolean;
  reasons: string[];
}

export interface ExecutionRevalidationReport {
  createdAt: string;
  rows: ExecutionRevalidationRow[];
  safe: number;
  changed: number;
  danger: number;
  totalOldProfit: number;
  totalNowProfit: number;
  totalDeltaProfit: number;
}

export interface ScanParams {
  system_name: string;
  ignored_system_ids?: number[];
  cargo_capacity: number;
  buy_radius: number;
  sell_radius: number;
  min_margin: number;
  sales_tax_percent: number;
  broker_fee_percent: number;
  split_trade_fees?: boolean;
  buy_broker_fee_percent?: number;
  sell_broker_fee_percent?: number;
  buy_sales_tax_percent?: number;
  sell_sales_tax_percent?: number;
  min_daily_volume?: number;
  max_investment?: number;
  min_item_profit?: number;
  min_period_roi?: number;
  max_dos?: number;
  min_demand_per_day?: number;
  purchase_demand_days?: number;
  min_s2b_per_day?: number;
  min_bfs_per_day?: number;
  min_s2b_bfs_ratio?: number;
  max_s2b_bfs_ratio?: number;
  avg_price_period?: number;
  shipping_cost_per_m3_jump?: number;
  /** Route security: 0 = all space, 0.45 = highsec only, 0.7 = min 0.7 */
  min_route_security?: number;
  /** Optional source-region scope for regional trade (empty = buy radius from System). */
  source_regions?: string[];
  /** Target region name for regional arbitrage (empty = search all by radius) */
  target_region?: string;
  /** Optional destination marketplace system for regional day trader. */
  target_market_system?: string;
  /** Optional destination marketplace location_id (station/structure). */
  target_market_location_id?: number;
  // Contract-specific filters
  min_contract_price?: number;
  max_contract_margin?: number;
  min_priced_ratio?: number;
  require_history?: boolean;
  contract_instant_liquidation?: boolean;
  contract_hold_days?: number;
  contract_target_confidence?: number;
  exclude_rigs_with_ship?: boolean;
  route_min_hops?: number;
  route_max_hops?: number;
  route_target_system_name?: string;
  route_min_isk_per_jump?: number;
  route_allow_empty_hops?: boolean;
  route_mode?: "balanced" | "fastest" | "safest" | string;
  route_ship_profile?: string;
  route_cargo_capacity?: number;
  route_minutes_per_jump?: number;
  route_dock_minutes?: number;
  route_safety_delay_percent?: number;
  // Player structures
  include_structures?: boolean;
  /** Category filter for regional day trader. Empty = all. */
  category_ids?: number[];
  /** When true, use lowest sell order at destination as revenue price instead of highest buy order. */
  sell_order_mode?: boolean;
  /** Flipper only: when true restrict sell-side to target_market_system only; when false allow any buy order within sell radius. Default true. */
  restrict_to_target_market?: boolean;
  /** Regional Trade only: include capped rejected rows with filter reasons for market-data debugging. */
  regional_diagnostic_mode?: boolean;
}

export interface ItemSearchResult {
  type_id: number;
  type_name: string;
  volume: number;
  group_id: number;
  group_name?: string;
  category_id: number;
}

export interface ItemMarketSummary {
  region_id: number;
  region_name: string;
  best_ask: number;
  best_ask_volume: number;
  best_bid: number;
  best_bid_volume: number;
  spread: number;
  spread_percent: number;
  sell_order_count: number;
  buy_order_count: number;
  sell_units: number;
  buy_units: number;
  sell_value_isk: number;
  buy_value_isk: number;
  sell_units_within_5_pct: number;
  buy_units_within_5_pct: number;
  buy_pressure_pct: number;
  liquidity_score: number;
  estimated_spread_value: number;
  depth_bands?: ItemDepthBand[];
}

export interface ItemDepthBand {
  band: string;
  sell_units: number;
  sell_value_isk: number;
  buy_units: number;
  buy_value_isk: number;
}

export interface ItemHistorySummary {
  days: number;
  avg_price: number;
  avg_volume: number;
  avg_value_isk: number;
  low_price: number;
  high_price: number;
  price_change_pct: number;
  volume_change_pct: number;
  volatility_pct: number;
  liquidity_days_5_pct: number;
}

export interface ItemCharacterSummary {
  assets: number;
  active_buy_orders: number;
  active_sell_orders: number;
  asset_value_isk: number;
  active_buy_isk: number;
  active_sell_isk: number;
  exposure_isk: number;
  coverage_days: number;
}

export interface ItemPersonalTradeSummary {
  buy_quantity: number;
  sell_quantity: number;
  buy_isk: number;
  sell_isk: number;
  matched_quantity: number;
  realized_pnl: number;
  realized_roi_pct: number;
  turnover_isk: number;
  last_trade_date?: string;
  archived_rows_used: number;
}

export interface ItemRestockSummary {
  signal: string;
  reason: string;
  suggested_action: string;
  recommended_max_units: number;
  recommended_max_isk: number;
  current_coverage: number;
  coverage_days: number;
  target_coverage_days: number;
  missing_units: number;
  max_entry_price: number;
  target_sell_price: number;
  worst_case_exit_price: number;
  min_spread_pct: number;
  edge_score: number;
  confidence_pct: number;
  risk_flags?: string[];
}

export interface ItemPeerTradeSummary {
  scope: string;
  label: string;
  archived_rows_used: number;
  buy_quantity: number;
  sell_quantity: number;
  matched_quantity: number;
  turnover_isk: number;
  realized_pnl: number;
  realized_roi_pct: number;
  last_trade_date?: string;
}

export interface ItemEdgeSummary {
  label: string;
  score: number;
  confidence_pct: number;
  recommendation: string;
  max_position_units: number;
  max_position_isk: number;
  daily_capacity: number;
  reason: string;
}

export interface ItemRecentTrade {
  date: string;
  side: string;
  quantity: number;
  unit_price: number;
  value_isk: number;
  location_name?: string;
}

export interface ItemIntelligence {
  type_id: number;
  type_name: string;
  volume: number;
  group_id: number;
  group_name?: string;
  category_id: number;
  market: ItemMarketSummary;
  history: ItemHistorySummary;
  character: ItemCharacterSummary;
  personal: ItemPersonalTradeSummary;
  peer: ItemPeerTradeSummary;
  edge: ItemEdgeSummary;
  restock: ItemRestockSummary;
  recent_trades?: ItemRecentTrade[];
  warnings?: string[];
}

export interface AppConfig {
  system_name: string;
  ignored_system_ids?: number[];
  cargo_capacity: number;
  buy_radius: number;
  sell_radius: number;
  min_margin: number;
  sales_tax_percent: number;
  broker_fee_percent: number;
  split_trade_fees?: boolean;
  buy_broker_fee_percent?: number;
  sell_broker_fee_percent?: number;
  buy_sales_tax_percent?: number;
  sell_sales_tax_percent?: number;
  min_daily_volume?: number;
  max_investment?: number;
  min_item_profit?: number;
  min_s2b_per_day?: number;
  min_bfs_per_day?: number;
  min_s2b_bfs_ratio?: number;
  max_s2b_bfs_ratio?: number;
  min_route_security?: number;
  avg_price_period?: number;
  min_period_roi?: number;
  max_dos?: number;
  min_demand_per_day?: number;
  purchase_demand_days?: number;
  shipping_cost_per_m3_jump?: number;
  source_regions?: string[];
  target_region?: string;
  target_market_system?: string;
  target_market_location_id?: number;
  category_ids?: number[];
  sell_order_mode?: boolean;
  regional_diagnostic_mode?: boolean;
  route_min_hops?: number;
  route_max_hops?: number;
  route_target_system_name?: string;
  route_min_isk_per_jump?: number;
  route_allow_empty_hops?: boolean;
  route_mode?: "balanced" | "fastest" | "safest" | string;
  route_ship_profile?: string;
  route_cargo_capacity?: number;
  route_minutes_per_jump?: number;
  route_dock_minutes?: number;
  route_safety_delay_percent?: number;
  alert_telegram: boolean;
  alert_discord: boolean;
  alert_desktop: boolean;
  alert_telegram_token: string;
  alert_telegram_chat_id: string;
  alert_discord_webhook: string;
  opacity: number;
  window_x: number;
  window_y: number;
  window_w: number;
  window_h: number;

  /** PLEX alert thresholds (PlexAlerts.tsx). below/above of 0 means that
   *  side is off, the same convention the client used when this lived in
   *  localStorage. */
  plex_alerts_enabled?: boolean;
  /** Server refuses /api/auth/esi-token when set (BrowserEsiSetting). */
  browser_esi_tokens_disabled?: boolean;
  plex_alert_below_price?: number;
  plex_alert_above_price?: number;
  plex_alert_on_ccp_sale?: boolean;
  plex_alert_on_signal_change?: boolean;

  /** Station Trading's persisted working context (StationTrading.tsx). */
  station_system_name?: string;
  station_station_id?: number;
  station_discount_bid_target?: number;
  station_operator_mode?: boolean;
  station_ignored_categories?: number[];

  /** PI Factory's settings panel (PIFactory.tsx's PersistedSettings). */
  pi_factory_system_name?: string;
  pi_factory_station_id?: number;
  pi_factory_poco_tax_pct?: number;
  pi_factory_sales_tax_pct?: number;
  pi_factory_broker_fee_pct?: number;
  pi_factory_buffer_days?: number;
  pi_factory_launchpad_m3?: number;

  /** The Order Desk's sort/filter/threshold prefs, round-tripped opaquely --
   *  parse with normalizeOrdersPrefs, never assume the shape here. */
  orders_prefs_json?: string;

  /** PresetPicker's "which preset is currently applied on this tab" pointer
   *  -- a JSON object of {[tab]: presetId}, presetId being a builtin id or a
   *  saved_presets row's id. Round-tripped opaquely; parse, never assume
   *  the shape here. */
  active_preset_ids_json?: string;
}

export interface AppStatus {
  sde_loaded: boolean;
  sde_systems: number;
  sde_types: number;
  esi_ok: boolean;
  esi_last_ok?: number; // Unix timestamp of last successful ESI check
  esi_error?: string; // Why the last health probe failed, when it did
  sde_build?: number; // SDE build being served
  sde_release_date?: string; // ISO date CCP released that build
  sde_latest_build?: number; // newest build CCP had at the last check
  sde_last_check?: number; // Unix time of the last update check
  sde_update_state?: "idle" | "checking" | "loading";
  sde_update_error?: string;
}

export type NdjsonMessage =
  | { type: "progress"; message: string }
  | { type: "result"; data: FlipResult[]; count: number }
  | { type: "error"; message: string };

export interface AuthCharacter {
  character_id: number;
  character_name: string;
  active: boolean;
}

export interface AuthStatus {
  logged_in: boolean;
  character_id?: number;
  character_name?: string;
  characters?: AuthCharacter[];
  auth_revision?: number;
  security_vault?: SecurityVaultStatus;
  security_migration_required?: boolean;
}

export interface HostedAccessPlan {
  id: string;
  name: string;
  expires_at?: string;
  renews_at?: string;
}

export interface HostedAccessUsage {
  used: number;
  limit?: number | null;
  remaining?: number | null;
  window: string;
  resets_at?: string;
}

export interface HostedAccessPayment {
  receiver_name?: string;
  receiver_character_id?: number | null;
  receiver_corporation_id?: number | null;
  amount_isk: number;
  reason_code: string;
  expires_at?: string;
  sent_marked_at?: string;
}

export interface HostedAccessPaymentHistoryItem {
  code: string;
  plan_id: string;
  amount_isk: number;
  status: "pending" | "matched" | "underpaid" | "expired" | "duplicate" | "unmatched" | "sender_mismatch" | "receiver_mismatch" | "cancelled" | string;
  created_at: string;
  expires_at: string;
  matched_at?: string;
  matched_amount_isk?: number;
  sent_marked_at?: string;
  note?: string;
}

export interface HostedAccessPlanOffer {
  id: string;
  name: string;
  price_isk: number;
  period_days: number;
  scan_limit_per_day?: number | null;
  station_ai_limit_per_day?: number | null;
  features?: string[];
}

export interface HostedAccessStatus {
  hosted: boolean;
  plan: HostedAccessPlan;
  status: "local" | "free" | "trial" | "active" | "grace" | "expired" | "blocked" | string;
  features: Record<string, boolean>;
  usage: Record<string, HostedAccessUsage>;
  payment?: HostedAccessPayment;
  payment_history?: HostedAccessPaymentHistoryItem[];
  available_plans?: HostedAccessPlanOffer[];
  upgrade_url?: string;
  message?: string;
}

export interface SecurityVaultStatus {
  available?: boolean;
  configured: boolean;
  mode?: "standard" | "private" | string;
  status?: string;
  schema_version?: number;
  checkpoint_version?: number;
  locked?: boolean;
  legacy_plaintext_auth?: boolean;
  plaintext_purged_at?: string;
  created_at?: string;
  updated_at?: string;
  security_migration_required?: boolean;
  private_unlock_required?: boolean;
  destructive_reset_available?: boolean;
  standard_background_sync?: boolean;
  zero_knowledge_local_storage?: boolean;
  field_encryption_active?: boolean;
  protected_fields?: string[];
}

export interface CharacterInfo {
  character_id: number;
  character_name: string;
  wallet: number;
  orders: CharacterOrder[];
  order_history: HistoricalOrder[];
  transactions: WalletTransaction[];
  assets: CharacterAsset[];
  industry_jobs: CharacterIndustryJob[];
  skills: SkillSheet | null;
  risk?: CharacterRiskSummary | null;
}

/** The hand-reset extractor timer for alpha accounts ESI can't see. */
export interface PIAlphaTimer {
  /** Empty until the timer is first started. */
  reset_at: string;
  cycle_days: number;
}

export interface PIPlanetRow {
  character_id: number;
  character_name: string;
  planet_id: number;
  planet_type: string;
  solar_system_id: number;
  solar_system_name: string;
  upgrade_level: number;
  num_pins: number;
  extractor_pins: number;
  factory_pins: number;
  storage_pins: number;
  idle_factory_pins: number;
  expired_extractor_pins: number;
  routed_pins: number;
  routed_quantity: number;
  extractor_units_per_day: number;
  extractor_value_isk_per_day: number;
  factory_input_isk_per_day: number;
  factory_output_isk_per_day: number;
  factory_net_isk_per_day: number;
  gross_isk_per_day: number;
  net_isk_per_day: number;
  missing_input_isk_per_day: number;
  cycle_health_score: number;
  production_chains: number;
  stored_quantity: number;
  stored_value_isk: number;
  estimated_daily_value_isk: number;
  estimated_monthly_value_isk: number;
  last_update: string;
  next_expiry: string;
  status: string;
  estimate_basis: string;
  product_flows?: PIProductFlow[];
  warnings?: string[];
}

export interface PIProductFlow {
  type_id: number;
  type_name: string;
  direction: string;
  source: string;
  units_per_day: number;
  value_isk_per_day: number;
  quantity_per_cycle: number;
  pin_count: number;
}

export interface PIPlanetsResponse {
  planets: PIPlanetRow[];
  count: number;
  warnings?: string[];
}

export interface CharacterOrder {
  order_id: number;
  type_id: number;
  location_id: number;
  region_id: number;
  price: number;
  volume_remain: number;
  volume_total: number;
  is_buy_order: boolean;
  duration: number;
  issued: string;
  type_name?: string;
  location_name?: string;
}

export interface HistoricalOrder {
  order_id: number;
  type_id: number;
  location_id: number;
  region_id: number;
  price: number;
  volume_remain: number;
  volume_total: number;
  is_buy_order: boolean;
  state: "cancelled" | "expired" | "fulfilled";
  issued: string;
  type_name?: string;
  location_name?: string;
}

export interface WalletTransaction {
  transaction_id: number;
  date: string;
  type_id: number;
  location_id: number;
  unit_price: number;
  quantity: number;
  is_buy: boolean;
  type_name?: string;
  location_name?: string;
  /** "char:<id>" or "corp:<corp>:<division>" — set only when the list can mix
   *  owners (i.e. when the request carried an owner scope). */
  wallet_key?: string;
  owner_name?: string;
}

export interface CharacterAsset {
  item_id: number;
  type_id: number;
  location_id: number;
  location_type: string;
  location_flag: string;
  quantity: number;
  is_singleton: boolean;
  is_blueprint_copy: boolean;
  type_name?: string;
  location_name?: string;
}

export interface CharacterIndustryJob {
  job_id: number;
  installer_id: number;
  facility_id: number;
  station_id?: number;
  activity_id: number;
  blueprint_id: number;
  blueprint_type_id: number;
  blueprint_location_id: number;
  output_location_id: number;
  runs: number;
  cost: number;
  licensed_runs?: number;
  probability?: number;
  product_type_id?: number;
  status: string;
  duration: number;
  start_date: string;
  end_date: string;
  pause_date?: string;
  completed_date?: string;
  completed_character_id?: number;
  successful_runs?: number;
  product_type_name?: string;
  blueprint_type_name?: string;
  facility_name?: string;
}

export interface SkillSheet {
  skills: { skill_id: number; active_skill_level: number }[];
  total_sp: number;
}

export interface CharacterRiskSummary {
  risk_score: number;
  risk_level: "safe" | "balanced" | "high" | string;
  var_95: number;
  var_99: number;
  es_95: number;
  es_99: number;
  typical_daily_pnl: number;
  worst_day_loss: number;
  sample_days: number;
  window_days: number;
  capacity_multiplier: number;
  low_sample?: boolean;
  var_99_reliable?: boolean;
}

// --- Undercut Monitor Types ---

export interface UndercutStatus {
  order_id: number;
  position: number;
  total_orders: number;
  best_price: number;
  undercut_amount: number;
  undercut_pct: number;
  suggested_price: number;
  book_levels: BookLevel[];
}

export interface BookLevel {
  price: number;
  volume: number;
  is_player: boolean;
}

export interface OrderDeskSummary {
  total_orders: number;
  buy_orders: number;
  sell_orders: number;
  needs_reprice: number;
  needs_cancel: number;
  /** Underwater sell orders: the ISK is already spent, so the panel prices
   *  cutting, holding and moving rather than the row asserting a verdict. */
  needs_review: number;
  total_notional: number;
  median_eta_days: number;
  avg_eta_days: number;
  worst_eta_days: number;
  unknown_eta_count: number;
}

export interface OrderDeskSettings {
  sales_tax_percent: number;
  broker_fee_percent: number;
  target_eta_days: number;
  warn_expiry_days: number;
  /** Floor under which a still-positive margin is flagged thin. */
  min_margin_percent: number;
}

export interface OrderDeskOrder {
  order_id: number;
  type_id: number;
  type_name: string;
  location_id: number;
  location_name: string;
  region_id: number;
  is_buy_order: boolean;
  price: number;
  volume_remain: number;
  volume_total: number;
  notional: number;
  net_unit_isk: number;
  net_notional: number;
  position: number;
  total_orders: number;
  book_available: boolean;
  best_price: number;
  suggested_price: number;
  undercut_amount: number;
  undercut_pct: number;
  queue_ahead_qty: number;
  top_price_qty: number;
  /** Raw blended ESI daily volume: both sides of the book, whole region. */
  avg_daily_volume: number;
  /** Fraction of that volume estimated to have executed against sell orders,
   *  0.10–0.90, or 0.50 when the spread cannot support an estimate. */
  sell_side_share: number;
  /** Fraction of the region's competitively-priced depth sitting at this
   *  station, used as the proxy for how much flow passes through it. */
  station_flow_share: number;
  /** avg_daily_volume narrowed by the two shares above and averaged over the
   *  ETA horizon — the flow that could actually reach this order. */
  estimated_fill_per_day: number;
  /** Days before the depth ahead clears and this order starts filling. */
  days_to_clear_queue: number;
  /** "weekday" when a day-of-week shape was applied, "flat" when history was
   *  too sparse for one, "none" when there is no flow estimate at all. */
  flow_basis: "weekday" | "flat" | "none" | string;
  eta_days: number;
  /** eta_days hit the 90-day ceiling; the real figure is unbounded. */
  eta_capped?: boolean;
  issued_at: string;
  expires_at: string;
  days_to_expire: number;
  recommendation: "hold" | "reprice" | "review" | "cancel" | string;
  reason: string;
  // Owner tags stamped by the api-layer aggregator when scope=all so the
  // multi-character Orders tab can group / filter by owning character.
  //
  // owner_kind says what character_id / character_name actually name:
  // "character" for a personal order, "corporation" for one held in the corp
  // wallet, where both fields are the corporation's. Absent on rows from
  // before corp orders entered the desk — treat that as "character".
  character_id?: number;
  character_name?: string;
  owner_kind?: "character" | "corporation" | string;
  /** The character whose standings and skills set this order's real broker fee
   *  and sales tax. For a personal order that is its owner; for a corporation
   *  order it is the issuer, who is routinely not the character the book was
   *  fetched through. The desk charges one rate pair per request, so this names
   *  whose profile those figures should be read against. */
  fee_character_id?: number;
  fee_character_name?: string;
  // Broker-fee-aware relist economics — populated when BrokerFeePercent > 0
  // on the request. Surfaced so the Orders tab can render the ⚠ warning
  // when the fee eats the theoretical gain.
  relist_fee_isk?: number;
  net_relist_gain_isk?: number;
  warn_unprofitable_relist?: boolean;
  // Profitability. margin_basis says which question was answerable for this
  // row: "book" (a buy order priced against the sell side of its own
  // station), "cost_basis" (a sell order priced against what the stock
  // actually cost, from the FIFO trade journal), or "none" when neither
  // input was available — in which case the margin numbers mean nothing and
  // the UI must render them as unknown rather than as zero.
  /** Buy rows: the price we assume we could resell at, an undercut of the
   *  best ask rather than the ask itself. */
  exit_price?: number;
  /** Where exit_price was read, when that is not the order's own station.
   *
   *  A bid parked a jump or two out of the hub to avoid its broker fee is
   *  ordinary practice, and such a station usually has no sell side of its
   *  own — so its honest exit is the trade station. Absent means the exit is
   *  local and takeable on the spot; present means a haul this app does not
   *  cost, which is why every surface showing the figure names the place. */
  exit_location_id?: number;
  exit_location_name?: string;
  /** Sell rows: average unit cost of the stock currently held. */
  cost_basis_isk?: number;
  margin_unit_isk: number;
  margin_percent: number;
  /** "target" is the fourth basis: a sell row with no cost basis but a hand-set
   *  target, measured against the target so the break-even guard has something
   *  to work with on exactly the rows that used to be unguarded. A shortfall
   *  against a target is a decision not going your way rather than a position
   *  underwater, so it is not coloured as a loss. */
  margin_basis: "book" | "cost_basis" | "target" | "none" | string;
  /** Positive but under settings.min_margin_percent. A warning only — it
   *  deliberately does not change the recommendation. */
  warn_thin_margin?: boolean;
  /** What the margin would become after repricing to suggested_price, on the
   *  same basis as the before figure so the two are comparable. */
  suggested_margin_unit_isk: number;
  suggested_margin_percent: number;
  /** After-margin is positive but under the floor. Unlike warn_thin_margin,
   *  taking the suggested price is what would cause it.
   *
   *  Set by the server whenever a different price exists, which is not the
   *  same as one being advised — see proposesReprice, which is what the UI
   *  gates on. */
  warn_thin_after_reprice?: boolean;

  // Range awareness, buy rows only — sell orders in EVE are always
  // station-range. order_range is this order's own range as ESI reports it;
  // competing_remote_bids counts how many orders ahead of you are standing
  // somewhere other than your station, which is the whole explanation for a
  // position that looks wrong against the station's own book.
  order_range?: string;
  competing_remote_bids?: number;

  /** A buy order parked well under the best reaching bid. Not a fault: the
   *  desk's queue, ETA and depth verdicts stand down for it entirely. */
  is_lowball?: boolean;
  /** is_lowball asserted by hand through a holding rule rather than inferred
   *  from distance — which also suppresses the price-level check an inferred
   *  lowball still gets. */
  patient_bid?: boolean;
  /** A lowball worth placing, from the item's own year, with the share of days
   *  its daily average actually sat at or below that price. */
  lowball_price?: number;
  lowball_fill_days_pct?: number;

  /** suggested_price × volume_remain, and on buy rows how much more ISK than
   *  now that commits. A bid chasing a book that has moved 10x passes every
   *  per-unit test ever written; this is the number that does not. */
  suggested_notional?: number;
  added_capital_isk?: number;
  /** Where the current and suggested prices sit in the item's own trailing
   *  year. Unmeasured — not zero — when percentile_basis is "none". */
  price_percentile?: number;
  suggested_price_percentile?: number;
  percentile_basis?: "history" | "none" | string;

  /** The holding rule in force for this type, the same one Assets → Positions
   *  edits. target_price floors a sell, max_bid_price caps a bid, and
   *  target_progress_pct is how far the market has come toward the target. */
  target_price?: number;
  target_progress_pct?: number;
  target_met?: boolean;
  max_bid_price?: number;
  has_holding_rule?: boolean;
}

export interface OrderDeskResponse {
  summary: OrderDeskSummary;
  orders: OrderDeskOrder[];
  settings: OrderDeskSettings;
  /** What the desk could not see, in words. An unreachable order *book* is
   *  reported per row as book_available=false, but a whole unreachable *owner*
   *  — a corp wallet with no role-holding character, a missing scope — has no
   *  row to hang off, and rendering nothing there reads as "no competition". */
  warnings?: string[];
}

// --- Disposition -----------------------------------------------------
// Answers the question a "review" row raises: this stock is underwater and
// the ISK is already spent, so what is it worth to cut, to wait, or to haul
// somewhere else? Fetched per order, on demand, when a row is expanded.

/** Whether today's price is a dip that has historically come back, or just
 *  where this item lives now. basis "none" means it could not be told —
 *  reason says which gate failed, and the hold plan is simply absent. It is
 *  never degraded into an optimistic guess. */
export interface RecoveryOutlook {
  basis: "history" | "none" | string;
  reason?: string;
  /** Fitted drift in percent per day. */
  trend_pct_day: number;
  /** How far below trend today sits, in residual standard deviations. */
  z_score: number;
  target_price: number;
  /** Empirical median days comparable dips took to return to trend. */
  median_days: number;
  episodes: number;
  window_days: number;
  samples: number;
}

/** One priced option. Every ISK figure covers the whole remaining quantity,
 *  because the decision is about the position rather than a unit of it. */
export interface DispositionPlan {
  kind: "cut" | "hold" | "move" | string;
  recommended: boolean;
  venue?: string;
  jumps?: number;
  exit_price: number;
  /** Proceeds after fees. Hitting a standing bid pays sales tax only;
   *  listing pays broker fee too. */
  gross_isk: number;
  haul_isk?: number;
  net_isk: number;
  /** Net against what the stock cost. Negative on every plan is normal for
   *  an underwater position — the question is which loses least. */
  profit_isk: number;
  days_to_realise: number;
  /** Net ISK valued at horizon_days, crediting whatever the plan frees
   *  early at the hurdle rate. This is the column plans are ranked on. */
  terminal_isk: number;
  notes?: string[];
}

export interface DispositionResponse {
  type_id: number;
  type_name?: string;
  qty: number;
  cost_basis_isk: number;
  position_isk: number;
  held_since?: string;
  unit_volume_m3?: number;
  /** The common date every plan is valued at: the slowest plan's own
   *  completion, so a plan that ties ISK up earns no credit. */
  horizon_days: number;
  /** Derived from the tab's own settings, not a separate knob:
   *  min_margin_percent / target_eta_days. */
  hurdle_pct_day: number;
  venues_priced: number;
  venues_skipped: number;
  recovery: RecoveryOutlook;
  plans: DispositionPlan[];
  /** Top two within 1% of each other — the call is a coin flip and the
   *  panel says so rather than picking a side. */
  too_close: boolean;
  /** Set when plans is empty. An empty list is never "nothing to do". */
  reason?: string;
}

export type StationCommandAction = "new_entry" | "reprice" | "hold" | "cancel";

export interface StationForecastBand {
  p50: number;
  p80: number;
  p95: number;
}

export interface StationCommandForecast {
  daily_volume: StationForecastBand;
  daily_profit: StationForecastBand;
  eta_days: StationForecastBand;
}

export interface StationCommandSuggestedOrder {
  order_id: number;
  is_buy_order: boolean;
  current_price: number;
  volume_remain: number;
  best_price: number;
  suggested_price: number;
  position: number;
  undercut_amount: number;
  relist_fee_isk: number;
  net_relist_gain_isk: number;
  warn_unprofitable_relist: boolean;
}

export interface StationCommandRow {
  trade: StationTrade;
  personalized_score: number;
  recommended_action: StationCommandAction;
  action_reason: string;
  priority: number;
  active_order_count: number;
  active_order_at_station: number;
  open_position_qty: number;
  expected_delta_daily_profit: number;
  forecast: StationCommandForecast;
  sell_suggestion?: StationCommandSuggestedOrder;
  buy_suggestion?: StationCommandSuggestedOrder;
}

export interface StationCommandSummary {
  rows: number;
  new_entry_count: number;
  reprice_count: number;
  hold_count: number;
  cancel_count: number;
  with_active_orders: number;
  with_open_positions: number;
}

export interface StationCommandResult {
  generated_at: string;
  summary: StationCommandSummary;
  rows: StationCommandRow[];
}

export interface StationCacheMeta {
  current_revision: number;
  last_refresh_at?: string;
  next_expiry_at?: string;
  min_ttl_sec: number;
  max_ttl_sec: number;
  regions: number;
  entries: number;
  stale: boolean;
}

export interface StationCommandResponse {
  generated_at: string;
  scope: "single" | "all";
  scan_scope: string;
  region_count: number;
  result_count: number;
  cache_meta?: StationCacheMeta;
  command: StationCommandResult;
  order_desk: OrderDeskResponse;
  inventory: {
    open_positions: number;
    open_quantity: number;
    transactions: number;
  };
}

export type StationTradeStateMode = "done" | "ignored";

export interface StationTradeState {
  user_id: string;
  tab: string;
  type_id: number;
  station_id: number;
  region_id: number;
  mode: StationTradeStateMode;
  until_revision: number;
  updated_at: string;
}

export interface StationAIContextRow {
  type_id: number;
  type_name: string;
  station_name: string;
  cts: number;
  margin_percent: number;
  daily_profit: number;
  daily_volume: number;
  s2b_bfs_ratio: number;
  action: string;
  reason: string;
  confidence: string;
  high_risk: boolean;
  extreme_price: boolean;
}

export interface StationAIContextSummary {
  total_rows: number;
  visible_rows: number;
  high_risk_rows: number;
  extreme_rows: number;
  avg_cts: number;
  avg_margin: number;
  avg_daily_profit: number;
  avg_daily_volume: number;
  actionable_rows: number;
}

export interface StationAIScanSnapshot {
  scope_mode: "radius" | "single_station" | "region_all";
  system_name: string;
  region_id: number;
  station_id: number;
  radius: number;
  min_margin: number;
  sales_tax_percent: number;
  broker_fee: number;
  split_trade_fees: boolean;
  buy_broker_fee_percent: number;
  sell_broker_fee_percent: number;
  buy_sales_tax_percent: number;
  sell_sales_tax_percent: number;
  cts_profile: string;
  min_daily_volume: number;
  min_item_profit: number;
  min_s2b_per_day: number;
  min_bfs_per_day: number;
  avg_price_period: number;
  min_period_roi: number;
  bvs_ratio_min: number;
  bvs_ratio_max: number;
  max_pvi: number;
  max_sds: number;
  limit_buy_to_price_low: boolean;
  flag_extreme_prices: boolean;
  include_structures: boolean;
  structures_applied: boolean;
  structure_count: number;
  structure_ids: number[];
}

export interface StationAIChatContext {
  tab_id?: string;
  tab_title?: string;
  system_name: string;
  station_scope: string;
  region_id: number;
  station_id: number;
  radius: number;
  min_margin: number;
  min_daily_volume: number;
  min_item_profit: number;
  scan_snapshot: StationAIScanSnapshot;
  summary: StationAIContextSummary;
  rows: StationAIContextRow[];
}

export interface StationAIHistoryMessage {
  role: "user" | "assistant";
  content: string;
}

export type StationAIProvider =
  | "openrouter"
  | "ollama"
  | "lmstudio"
  | "unsloth"
  | "openai_compatible";

export interface StationAIChatRequest {
  provider: StationAIProvider;
  /** OpenAI-compatible `/v1` root for local providers. Ignored for OpenRouter. */
  base_url?: string;
  api_key: string;
  model: string;
  planner_model?: string;
  temperature: number;
  max_tokens: number;
  assistant_name: string;
  locale: "ru" | "en";
  user_message: string;
  enable_wiki_context?: boolean;
  enable_web_research?: boolean;
  enable_planner?: boolean;
  wiki_repo?: string;
  history?: StationAIHistoryMessage[];
  context: StationAIChatContext;
}

export interface StationAIChatResponse {
  answer: string;
  provider: string;
  model: string;
  assistant: string;
  intent?: string;
  pipeline?: {
    planner_enabled?: boolean;
    planner_model?: string;
    response_mode?: string;
    context_level?: string;
    agents?: string[];
  };
  warnings?: string[];
  provider_id?: string;
  provider_usage?: Record<string, unknown>;
  usage?: StationAIUsage;
}

export interface StationAIUsage {
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
}

export interface StationAIModelsRequest {
  provider: StationAIProvider;
  base_url?: string;
  api_key?: string;
}

export interface StationAIModelsResponse {
  provider: string;
  base_url: string;
  models: string[];
}

export type StationAIStreamMessage =
  | {
      type: "progress";
      message: string;
      progress_pct?: number;
      prompt_tokens_est?: number;
      completion_tokens_est?: number;
      total_tokens_est?: number;
    }
  | {
      type: "delta";
      delta: string;
      progress_pct?: number;
      completion_tokens_est?: number;
      total_tokens_est?: number;
    }
  | ({
      type: "usage";
      progress_pct?: number;
    } & StationAIUsage)
  | ({
      type: "result";
      progress_pct?: number;
      progress_text?: string;
    } & StationAIChatResponse)
  | { type: "error"; message: string };

// --- Industry Types ---

export interface IndustryParams {
  type_id: number;
  runs: number;
  activity_mode?: "auto" | "manufacturing" | "reaction" | "invention";
  me: number; // Material Efficiency 0-10
  te: number; // Time Efficiency 0-20
  system_name: string;
  station_id?: number; // Optional station/structure ID for price lookup
  /** Optional pricing-system override. When present, product/material market
   *  prices are read from this system's region instead of `system_name`'s.
   *  Lets users build in one place (cost index / rigs) and sell in another. */
  pricing_system_name?: string;
  pricing_station_id?: number;
  facility_tax: number;
  structure_bonus: number;
  broker_fee?: number;
  sales_tax_percent?: number;
  max_depth?: number;
  own_blueprint?: boolean;
  blueprint_cost?: number;
  blueprint_is_bpo?: boolean;
  invention_chance?: number;
  /** Multiplier applied to the per-product SDE base probability when
   *  invention_chance is 0. Used by the decryptor picker so the frontend
   *  doesn't need to know each product's base chance. 0 or 1 = no change. */
  invention_chance_mult?: number;
  decryptor_cost?: number;
  /** Decryptor typeID the user picked. Threaded to the analyzer so the
   *  invention step's per-step material bill includes a row for the
   *  decryptor (one per attempt), and the invention task's display name
   *  can surface "with Decryptor X" without a separate SDE lookup on the
   *  client. Zero = no decryptor. */
  decryptor_type_id?: number;
  invention_output_runs?: number;
  /** Global build-vs-buy override for sub-materials.
   *   "auto" (default) — pick whichever is cheaper per node.
   *   "buy_all"        — force buy on every sub-material with a market price.
   *   "build_all"      — force build on every buildable sub-material. */
  build_mode?: "auto" | "buy_all" | "build_all";
  /** When true, reaction-only child materials are treated as buy-from-market
   *  instead of being expanded into a reaction step. Matches the workflow
   *  of a builder who doesn't run reactions. Ignored at the analyzed root. */
  skip_reactions?: boolean;
  /** Standup rig typeIDs fitted to the build structure (0-3). Empty = no
   *  rig math applied. Rigs whose FitsStructureGroups doesn't include the
   *  hull's groupID are silently dropped server-side. */
  structure_rig_type_ids?: number[];
  /** Structure hull typeID (Raitaru=35825, Azbel=35826, Sotiyo=35827,
   *  Athanor, Tatara, etc.). Zero = no player structure (rig math skipped). */
  structure_type_id?: number;
  /** Hull-inherent job-cost reduction % (Raitaru 3, Azbel 4, Sotiyo 5;
   *  refineries typically 0). Applied multiplicatively on top of rig-derived
   *  cost reductions. */
  structure_job_cost_reduction?: number;
  /** How to quote the sell price for the built product. "sell_to_sell"
   *  (default) uses the best-ask list price; "sell_to_buy" dumps into the
   *  buy order book. */
  revenue_model?: "sell_to_sell" | "sell_to_buy";
  /** How to quote the buy-side cost of materials. "buy_to_sell" (default)
   *  walks the sell order book for immediate purchase; "buy_to_buy" uses the
   *  best-bid quote for a patient buy order. */
  cost_model?: "buy_to_sell" | "buy_to_buy";
  /** Optional owned-blueprint index — { product_type_id, me, te } per entry.
   *  Threaded into the analyzer so sub-tree recursion uses each product's
   *  OWN blueprint ME/TE instead of cascading the top-level's. The Analysis
   *  tab fetches this once per session via getAuthIndustryOwnedBlueprints
   *  and passes it on every analyze call — matches the scanner's server-side
   *  index (buildOwnedBlueprintIndex). Omit for anonymous / unauthenticated
   *  callers; the analyzer falls back to legacy cascade in that case. */
  /** Components the user already holds (character + corp hangars). The
   *  analyzer draws sub-components from this before planning builds:
   *  fully covered → no build step; partly covered → builds the rest.
   *  The analyzed item itself is never taken from stock. */
  owned_stock?: Array<{ type_id: number; quantity: number }>;
  owned_blueprints?: Array<{
    product_type_id: number;
    me: number;
    te: number;
    /** Copy-step gating: true + available_runs=0 means "user has a BPO
     *  but zero BPCs" — analyzer prepends a copying job before invention.
     *  Absent (default false) preserves legacy behavior. */
    is_bpo?: boolean;
    /** Total BPC runs available for this product. BPOs contribute 0. */
    available_runs?: number;
    /** Optional ME research goal — analyzer emits research_material step
     *  when owned ME < target_me. Zero = no goal. */
    target_me?: number;
    /** Optional TE research goal — same semantics for time efficiency. */
    target_te?: number;
  }>;
}

/** Wire shape of a Standup rig catalog entry, served by GET /api/industry/structure-rigs. */
export interface StructureRig {
  type_id: number;
  name: string;
  group_id: number;
  group_name: string;
  meta_group_id: number;    // 53 = T2, 54 = T1
  rig_size: number;         // 2=M, 3=L, 4=XL
  family: string;           // "engineering" | "reaction"
  activity: string;         // "manufacturing" | "reaction" | "invention" | "copying"
  product_category_ids: number[];
  product_group_ids: number[];
  product_meta_group_ids: number[];
  affinity_description: string;
  me_bonus: number;         // negative % (reduction). 0 = no ME effect
  te_bonus: number;
  cost_bonus: number;
  hi_sec_mult: number;      // 0 = cannot run in hisec
  low_sec_mult: number;
  null_sec_mult: number;
  fits_structure_groups: number[];
}

export interface StructureRigsResponse {
  rigs: StructureRig[];
}

export interface BlueprintInfo {
  blueprint_type_id: number;
  product_quantity: number;
  me: number;
  te: number;
  time: number;
  activity?: string;
  probability?: number;
}

export interface MaterialNode {
  type_id: number;
  type_name: string;
  quantity: number;
  activity?: string;
  runs?: number;
  is_base: boolean;
  buy_price: number;
  material_cost?: number;
  build_cost: number;
  should_build: boolean;
  job_cost: number;
  children: MaterialNode[] | null;
  blueprint: BlueprintInfo | null;
  depth: number;
  /** Set when the analyzer picks a mixed buy+build strategy for this
   *  material — buy the cheap head of the sell-order book that beats
   *  per-unit build cost, build the remainder. When true, buy_units +
   *  build_units == quantity, and the total sourcing cost is
   *  buy_portion_cost + build_portion_cost (not buy_price or build_cost).
   *  should_build remains true (some units are being built). */
  should_split?: boolean;
  buy_units?: number;
  build_units?: number;
  /** Walked cost of the buy portion from sell orders. */
  buy_portion_cost?: number;
  /** Pro-rated build cost for the build portion — build_cost × build_units / quantity. */
  build_portion_cost?: number;
  /** Units of `quantity` taken from the user's own stock (owned_stock).
   *  runs / children cover only quantity − stock_units. */
  stock_units?: number;
  /** Market value of the stock part, already included in build_cost. */
  stock_value?: number;
}

export interface FlatMaterial {
  type_id: number;
  type_name: string;
  quantity: number;
  unit_price: number;
  total_price: number;
  volume: number;
}

export interface IndustryActivityStepMaterial {
  type_id: number;
  type_name?: string;
  quantity: number;
}

export interface IndustryActivityStep {
  activity: "manufacturing" | "reaction" | "invention" | "copy" | "research_material" | "research_time" | string;
  blueprint_type_id: number;
  blueprint_name: string;
  product_type_id: number;
  product_name: string;
  runs: number;
  output_quantity: number;
  material_cost: number;
  job_cost: number;
  total_cost: number;
  time_seconds: number;
  probability?: number;
  expected_attempts?: number;
  /** True when blueprint_type_id is a T2 BPC (produced via invention) — the
   *  plan-patch builder uses this to default is_bpo=false on sub-BPs. */
  blueprint_is_bpc?: boolean;
  reason?: string;
  /** Per-step material bill. Populated for invention (datacores), copy, and
   *  research steps. Empty for manufacturing/reaction — their materials
   *  live in the material tree and are already captured by flat_materials.
   *  The plan-patch builder attributes these to the step's task_id AND
   *  subtracts them from flat_materials before the mfg-task attribution,
   *  so material_diff totals stay accurate. */
  materials?: IndustryActivityStepMaterial[];
  /** Decryptor typeID chosen for this invention step. Zero when none.
   *  Surfaced on the task label so the user knows which decryptor to grab
   *  in-game without expanding the row. */
  decryptor_type_id?: number;
  decryptor_name?: string;
}

export interface IndustryAnalysis {
  target_type_id: number;
  target_type_name: string;
  runs: number;
  total_quantity: number;
  market_buy_price: number;
  total_build_cost: number;
  optimal_build_cost: number;
  savings: number;
  savings_percent: number;
  sell_revenue: number;
  profit: number;
  profit_percent: number;
  maker_sell_revenue?: number;
  maker_sell_profit?: number;
  instant_sell_revenue?: number;
  instant_sell_profit?: number;
  instant_sell_available?: boolean;
  /** Raw per-unit best ask (before sales tax + broker fee) in the pricing
   *  region — matches the number in the in-game market window. */
  unit_ask_price?: number;
  /** Raw per-unit best bid in the pricing region. */
  unit_bid_price?: number;
  /** Total units visible on the sell / buy side in the pricing region. */
  ask_depth_units?: number;
  bid_depth_units?: number;
  /** Distinct active sell / buy order counts in the pricing region. */
  ask_orders_count?: number;
  bid_orders_count?: number;
  isk_per_hour: number;
  manufacturing_time: number;
  total_activity_time?: number;
  total_job_cost: number;
  total_material_cost?: number;
  invention_cost?: number;
  invention_job_cost?: number;
  invention_attempts?: number;
  invention_probability?: number;
  /** Slice of invention_cost covering T2 BPC runs already in the hangar at
   *  matching ME/TE. Those runs carry no invention step and their datacores
   *  aren't on the shopping list, but the cost stays in the basis priced as
   *  replacement value — so profit is the same as if nothing were owned. */
  invention_replacement_cost?: number;
  /** Manufacturing runs the owned T2 BPC covers. */
  invention_covered_runs?: number;
  activity_mode?: "auto" | "manufacturing" | "reaction" | "invention" | string;
  activity_plan?: IndustryActivityStep[];
  material_tree: MaterialNode;
  flat_materials: FlatMaterial[];
  system_cost_index: number;
  region_id: number;
  region_name?: string;
  blueprint_cost_included: number;
  /** EVE-canonical Job Installation Cost breakdown, aggregated across the
   *  whole activity tree (including invention). NetInstall matches
   *  total_job_cost within rounding. */
  job_cost_breakdown?: {
    eiv: number;
    system_cost: number;       // EIV × SCI
    structure_bonus: number;   // reduction in ISK (positive)
    rig_bonus: number;         // reduction in ISK (positive)
    gross_install: number;     // system_cost − structure_bonus − rig_bonus
    facility_tax: number;      // gross_install × facility_tax%
    scc_surcharge: number;     // EIV × 4% (CCP flat fee)
    net_install: number;       // gross_install + facility_tax + scc_surcharge
  };
}

export type NdjsonIndustryMessage =
  | { type: "progress"; message: string }
  | { type: "result"; data: IndustryAnalysis }
  | { type: "error"; message: string };

// --- Profitable blueprints scanner ---

export interface ProfitableScanRequest {
  scope: "single" | "all";
  character_id?: number;
  location_ids?: number[];
  default_bpc_runs?: number;
  include_corp_blueprints?: boolean;

  build_system_name: string;
  /** System whose region is queried for product/material market prices. When
   *  omitted, the backend falls back to the build system's region (legacy
   *  behavior). */
  pricing_system_name?: string;
  pricing_station_id?: number;
  facility_tax?: number;
  structure_bonus?: number;
  broker_fee?: number;
  sales_tax_percent?: number;
  runs_per_job: number;
  max_depth?: number;

  min_isk_per_hour?: number;
  min_profit?: number;
  min_margin_percent?: number;

  // Cap on how many BP groups the backend analyzes for this scan.
  // Backend default is 500; hard ceiling is 20000.
  max_blueprints?: number;

  // Which kinds of blueprints to include. Default "bpo".
  blueprint_filter?: "bpo" | "bpc" | "both";

  // When true, each BP with an invention activity is fanned out to its
  // T2 outputs and scored in invention mode. Independent of T3.
  include_t2_invention?: boolean;
  // When true, T3 invention paths (Tactical Destroyers, Strategic Cruisers,
  // T3 Subsystems) are included. Source BPs are typically relic BPs (Hull
  // Sections, Ancient Relics) that the user rarely owns — with `include_unowned`
  // also on, synthetic groups cover invention-only relic BPs so the T3 path
  // still surfaces. Independent of T2.
  include_t3_invention?: boolean;
  /** When true, reaction BPs (fuel-block formulas, moon composites, hybrid
   *  polymers) emit reaction rows scored via reaction mode. Off by default. */
  include_reactions?: boolean;
  /** When true, reaction-only child materials are treated as buy-from-market
   *  instead of expanded into a reaction step. Matches the "I don't run
   *  reactions, I just buy the components" workflow. */
  skip_reactions?: boolean;
  /** Standup rig loadout for the build structure. Same semantics as the
   *  Analyze request. */
  structure_rig_type_ids?: number[];
  structure_type_id?: number;
  structure_job_cost_reduction?: number;
  /** How to quote the sell price for the built product. Same semantics as
   *  the Analyze request. */
  revenue_model?: "sell_to_sell" | "sell_to_buy";
  /** How to quote the buy-side cost of materials. Same semantics as the
   *  Analyze request. */
  cost_model?: "buy_to_sell" | "buy_to_buy";
  // Product category filter (SDE CategoryID). Empty/omitted = all categories.
  // Common IDs: 6=Ships, 7=Modules, 8=Charges, 17=Commodity, 18=Drone,
  // 20=Implant, 22=Deployable, 32=Subsystem, 34=Material, 35=Component,
  // 65/66=Structure.
  type_categories?: number[];
  // Effective invention params (decryptor deltas baked in on the frontend).
  invention_me_base?: number;
  invention_te_base?: number;
  invention_chance_mult?: number;
  invention_output_runs?: number;
  decryptor_cost?: number;

  // When true, extend the scan with synthetic groups for every marketable
  // SDE blueprint the user doesn't own — surfacing buy-and-build candidates.
  include_unowned?: boolean;
  /** Assumed ME on synthetic unowned groups (default 10). */
  unowned_default_me?: number;
  /** Assumed TE on synthetic unowned groups (default 20). */
  unowned_default_te?: number;

  // When true, the backend skips the ESI blueprint fetch and rescores the
  // supplied reuse_groups instead. Used by the "Refresh prices" button.
  skip_blueprint_fetch?: boolean;
  reuse_groups?: ProfitableScanReuseRow[];
}

export interface ProfitableScanReuseRow {
  blueprint_type_id: number;
  is_bpo: boolean;
  me: number;
  te: number;
  owned_quantity: number;
  available_runs: number;
  location_ids: number[];
  /** Preserves the owned/unowned tag through refresh so synthetic rows
   *  aren't re-tagged as owned on rescore. */
  owned?: boolean;
}

export interface ProfitableScanRow {
  blueprint_type_id: number;
  blueprint_name: string;
  product_type_id: number;
  product_name: string;
  /** Product's SDE group name (e.g. "Heavy Assault Cruiser"). Optional
   *  for backwards compat with cached scan results from older builds. */
  group_name?: string;
  /** Product's SDE category name (e.g. "Ship"). Optional as above. */
  category_name?: string;
  owned_quantity: number;
  is_bpo: boolean;
  available_runs: number;
  me: number;
  te: number;
  location_ids: number[];
  runs: number;
  profit: number;
  profit_percent: number;
  isk_per_hour: number;
  optimal_build_cost: number;
  sell_revenue: number;
  manufacturing_time: number;
  /** True when this row comes from a BP the user actually owns. False for
   *  synthetic rows added when include_unowned is on. */
  owned?: boolean;

  // Invention-specific fields. "" / 0 for T1 manufacturing rows.
  scan_mode?: "t1_mfg" | "t2_invention" | "t3_invention" | "reaction";
  invention_source_bp_id?: number;
  invention_source_bp_name?: string;
  invention_output_bp_id?: number; // T2 BPC typeID
  invention_output_bp_name?: string; // T2 BPC name
  invention_probability?: number; // effective per-attempt (0..1)
  expected_attempts?: number;
  attempts_cap?: number; // -1 = unlimited (BPO source)
  attempts_cap_exceeded?: boolean;
  /** Winning decryptor key for T2 rows — the scanner auto-picks the highest-
   *  ISK/h decryptor per row (or "none" if no decryptor is best). Empty on
   *  T1 rows. Frontend maps this back through DECRYPTORS[key] for display. */
  best_decryptor_key?: string;
  /** Base BPC runs from ONE invention success for this specific target,
   *  from the SDE invention activity. 1 for T2 ships, 10 for T2 modules /
   *  ammo / drones, 3 for T3 subsystems, 0 for T1 rows. Decryptor bonuses
   *  stack on top; passed to effectiveInventionParams so ship rows aren't
   *  scored as if invention minted 10-run BPCs (which inflated profit ~10x). */
  output_bpc_runs?: number;

  /** Average units traded per day over `period_days` in the pricing region. */
  product_daily_volume?: number;
  /** ISK profit realized over `period_days` when sales are capped by market
   *  absorption. Falls below (profit × runs) when market volume is thin. */
  period_profit?: number;
  /** period_profit / (unit_cost × units_producible_in_period) × 100. Equals
   *  profit_percent when market absorbs all output; drops as unsold inventory
   *  grows. Captures the "shortage fills before I finish" penalty. */
  period_margin?: number;
  /** Window used for period stats (server-controlled; typically 30). */
  period_days?: number;
  /** Units of product produced per one blueprint run. 1 for most modules,
   *  100 for charges, higher for drones/ammo. Used by the add-to-project
   *  modal to convert market-demand units → BP runs when suggesting a
   *  default runs value. Zero/undefined = fall back to 1. */
  output_qty_per_run?: number;

  /** Cost breakdown for the profit-math tooltip. All in ISK. */
  total_material_cost?: number;
  total_job_cost?: number;
  invention_cost?: number;
  /** Units produced across the whole plan (Runs × output_qty_per_run for
   *  T1; equivalent for T2/T3 invention including expected successes). */
  total_quantity?: number;
  /** Per-unit sell price AFTER sales tax + broker fee. Equals
   *  sell_revenue / total_quantity server-side. */
  unit_sell_price?: number;
  /** Per-unit best ask in the scanner's pricing region BEFORE tax/broker —
   *  the number the user sees listed in the in-game market window. Lets
   *  the scanner UI show "1 unit list price" alongside per-batch profit
   *  so the user can spot a moon-price outlier at a glance. Zero when the
   *  pricing region has no visible sell orders for the type. */
  unit_ask_price?: number;
  /** Per-unit best bid in the scanner's pricing region — sits next to
   *  unit_ask_price in tooltips so the spread is obvious. */
  unit_bid_price?: number;
  /** Total units visible on the sell / buy side of the pricing-region
   *  order book. When ask_depth_units is small next to total_quantity,
   *  the row's Profit is unreliable — the lone bait seller can't absorb
   *  a real batch. Surfaced in the scanner UI so a "+1B on a T2 rig" row
   *  is immediately auditable. */
  ask_depth_units?: number;
  bid_depth_units?: number;
  /** Number of distinct active sell / buy orders in the pricing region.
   *  Complements depth — 100 units in 20 sellers is a healthy market,
   *  100 units in 1 seller is a single listing that could pull anytime. */
  ask_orders_count?: number;
  bid_orders_count?: number;
  /** Volume-weighted average per-unit price this product actually traded
   *  at in the pricing region over the last 30 days. Anti-moon-price
   *  signal: when the current best sell order sits at 100M/unit but the
   *  item historically trades at 5M, this is 5M. period_profit now uses
   *  this price (not the best sell order) as the revenue basis so the
   *  30d projection stays grounded in what the market actually pays. */
  regional_avg_price_30d?: number;
  /** Same volume-weighted traded average over the last 7 days only. Against
   *  regional_avg_price_30d it is a direction: a build takes one to two weeks
   *  to deliver, so an item whose last week traded well under its month
   *  average will not pay the 30d price by the time the batch lands.
   *  Undefined or 0 when the product did not trade in the last 7 days, which
   *  is not the same as a flat price. */
  regional_avg_price_7d?: number;
  /** Per-unit profit computed against regional_avg_price_30d instead of
   *  the current best ask: the traded average run through the same sales
   *  tax + broker multiplier, minus per-unit build cost. This is the
   *  grounded counterpart to `profit` and the basis of the Score column
   *  — ranking on `profit` would inherit every moon-price outlier.
   *  Undefined/zero when the product has no 30d trade history; negative
   *  when it trades below build cost. */
  unit_profit_30d?: number;
}

/** One starred row in the Discover scanner. Identity is
 *  (blueprint, product, scan mode) rather than just the blueprint, because
 *  one BPO fans out to several invention products and each is its own row. */
export interface IndustryBlueprintFavorite {
  blueprint_type_id: number;
  product_type_id: number;
  scan_mode: string;
  is_bpo: boolean;
  blueprint_name: string;
  product_name: string;
  added_at: string;
}

export interface ProfitableScanStats {
  owned_blueprint_groups: number;
  analyzed: number;
  skipped_no_activity: number;
  skipped_filtered: number;
  errors: number;
  cap_hit: number;
}

export interface ProfitableScanResponse {
  rows: ProfitableScanRow[];
  warnings: string[];
  stats: ProfitableScanStats;
}

export type NdjsonProfitableScanMessage =
  | { type: "progress"; message: string }
  | { type: "result"; data: ProfitableScanResponse }
  | { type: "error"; message: string };

export interface BuildableItem {
  type_id: number;
  type_name: string;
  has_blueprint: boolean;
  // True when this item's blueprint is a T2 BPC (produced by some other
  // blueprint's invention activity). Analyze tab uses it to default ME/TE
  // to 2/4 instead of 10/20.
  is_t2_bp?: boolean;
  // Base runs per successful invention (before decryptor bonuses). Present
  // on invented items only: 10 for T2 modules, 100 for T2 ammo, 1 for T2/T3
  // ships. Analyze tab uses it to auto-scale the "runs" field to one full
  // BPC so invention cost amortizes across a real BPC's output.
  base_invention_runs?: number;
}

export interface IndustrySystem {
  solar_system_id: number;
  solar_system_name: string;
  manufacturing: number;
  reaction: number;
  copying: number;
  invention: number;
}

export type IndustryProjectStatus =
  | "draft"
  | "planned"
  | "active"
  | "completed"
  | "archived";

export type IndustryTaskStatus =
  | "planned"
  | "ready"
  | "active"
  | "paused"
  | "completed"
  | "blocked"
  | "cancelled";

export type IndustryJobStatus =
  | "planned"
  | "queued"
  | "active"
  | "paused"
  | "completed"
  | "failed"
  | "cancelled";

export interface IndustryProject {
  id: number;
  user_id: string;
  name: string;
  status: IndustryProjectStatus;
  strategy: "conservative" | "balanced" | "aggressive";
  notes: string;
  params: unknown;
  created_at: string;
  updated_at: string;

  // Summary counts populated by GET /api/auth/industry/projects for the
  // Projects Overview dashboard. Zero from single-project endpoints.
  tasks_total?: number;
  tasks_done?: number;
  jobs_total?: number;
  jobs_done?: number;
  materials_total?: number;
  materials_to_buy?: number;
  blueprints_total?: number;
  blueprints_missing?: number;
}

export interface IndustryTaskPlanInput {
  // Source task ID used to remap links on replace/append plan apply.
  task_id?: number;
  // Existing task ID, or negative row ref (-1 = first task row in current patch).
  parent_task_id?: number;
  name: string;
  activity: string;
  product_type_id?: number;
  target_runs?: number;
  planned_start?: string;
  planned_end?: string;
  priority?: number;
  status?: IndustryTaskStatus;
  constraints?: unknown;
  // Plan-time expected value, captured at commit. Only set on tasks whose
  // product is actually sold (the plan's output), so summing across every
  // task in a project yields the project total without double-counting
  // intermediate components.
  expected_unit_revenue?: number;
  expected_unit_cost?: number;
  expected_output_qty?: number;
}

export interface IndustryJobPlanInput {
  // Existing task ID, or negative row ref (-1 = first task row in current patch).
  task_id?: number;
  character_id?: number;
  facility_id?: number;
  activity: string;
  runs?: number;
  duration_seconds?: number;
  cost_isk?: number;
  status?: IndustryJobStatus;
  started_at?: string;
  finished_at?: string;
  external_job_id?: number;
  notes?: string;
}

export interface IndustryMaterialPlanInput {
  task_id?: number;
  type_id: number;
  type_name?: string;
  required_qty?: number;
  available_qty?: number;
  buy_qty?: number;
  build_qty?: number;
  unit_cost_isk?: number;
  source?: "market" | "stock" | "build" | "reprocess" | "contract";
}

export interface IndustryBlueprintPoolInput {
  blueprint_type_id: number;
  blueprint_name?: string;
  location_id?: number;
  quantity?: number;
  me?: number;
  te?: number;
  is_bpo?: boolean;
  available_runs?: number;
}

export interface IndustryPlanSchedulerInput {
  enabled?: boolean;
  slot_count?: number;
  max_job_runs?: number;
  max_job_duration_seconds?: number;
  window_days?: number;
  queue_status?: IndustryJobStatus;
}

/** Result of re-splitting a committed project's outstanding jobs. */
export interface IndustryJobResplitSummary {
  project_id: number;
  /** Jobs left untouched because the user had already acted on them. */
  jobs_preserved: number;
  jobs_removed: number;
  jobs_created: number;
  tasks_resplit: number;
  /** Tasks whose runs were already fully covered, so nothing was re-planned. */
  tasks_skipped: number;
  warnings?: string[];
  updated_at: string;
}

export interface IndustryPlanPatch {
  replace?: boolean;
  replace_blueprints?: boolean;
  project_status?: IndustryProjectStatus;
  tasks?: IndustryTaskPlanInput[];
  jobs?: IndustryJobPlanInput[];
  materials?: IndustryMaterialPlanInput[];
  blueprints?: IndustryBlueprintPoolInput[];
  scheduler?: IndustryPlanSchedulerInput;
  strict_bp_bypass?: boolean;
}

export interface IndustryPlanSummary {
  project_id: number;
  project_status: IndustryProjectStatus;
  replaced: boolean;
  tasks_inserted: number;
  jobs_inserted: number;
  materials_upserted: number;
  blueprints_upserted: number;
  scheduler_applied?: boolean;
  jobs_split_from?: number;
  jobs_planned_total?: number;
  warnings?: string[];
  updated_at: string;
}

export interface IndustryTaskPreview {
  input_index: number;
  task_id: number;
  parent_task_id: number;
  name: string;
  activity: string;
  target_runs: number;
  planned_start: string;
  planned_end: string;
  priority: number;
}

export interface IndustryPlanPreview {
  project_id: number;
  replace: boolean;
  summary: IndustryPlanSummary;
  tasks: IndustryTaskPreview[];
  jobs: IndustryJobPlanInput[];
  warnings: string[];
}

export interface IndustryJob {
  id: number;
  user_id: string;
  project_id: number;
  task_id: number;
  character_id: number;
  facility_id: number;
  activity: string;
  runs: number;
  duration_seconds: number;
  cost_isk: number;
  status: IndustryJobStatus;
  started_at: string;
  finished_at: string;
  external_job_id: number;
  notes: string;
  created_at: string;
  updated_at: string;
}

export interface IndustryLedgerEntry {
  job_id: number;
  project_id: number;
  project_name: string;
  task_id: number;
  task_name: string;
  character_id: number;
  facility_id: number;
  activity: string;
  runs: number;
  duration_seconds: number;
  cost_isk: number;
  status: IndustryJobStatus;
  started_at: string;
  finished_at: string;
  external_job_id: number;
  notes: string;
  updated_at: string;
}

export interface IndustryLedger {
  project_id: number;
  status_filter: string;
  limit: number;
  total: number;
  planned: number;
  active: number;
  completed: number;
  failed: number;
  cancelled: number;
  total_cost_isk: number;
  entries: IndustryLedgerEntry[];
}

export interface IndustryTaskRecord {
  id: number;
  user_id: string;
  project_id: number;
  parent_task_id: number;
  name: string;
  activity: string;
  product_type_id: number;
  target_runs: number;
  planned_start: string;
  planned_end: string;
  priority: number;
  status: IndustryTaskStatus;
  constraints: unknown;
  // Plan-time expected value; zero on intermediate (component/invention/copy)
  // tasks. See IndustryTaskPlanInput.
  expected_unit_revenue: number;
  expected_unit_cost: number;
  expected_output_qty: number;
  created_at: string;
  updated_at: string;
}

export interface IndustryMaterialPlanRecord {
  id: number;
  user_id: string;
  project_id: number;
  task_id: number;
  type_id: number;
  type_name: string;
  required_qty: number;
  available_qty: number;
  buy_qty: number;
  build_qty: number;
  unit_cost_isk: number;
  source: "market" | "stock" | "build" | "reprocess" | "contract";
  updated_at: string;
}

export interface IndustryBlueprintPoolRecord {
  id: number;
  user_id: string;
  project_id: number;
  blueprint_type_id: number;
  blueprint_name: string;
  location_id: number;
  quantity: number;
  me: number;
  te: number;
  is_bpo: boolean;
  available_runs: number;
  updated_at: string;
}

export interface IndustryMaterialDiff {
  type_id: number;
  type_name: string;
  required_qty: number;
  available_qty: number;
  buy_qty: number;
  build_qty: number;
  missing_qty: number;
  /** Packaged m³ per unit from the SDE, stamped by the snapshot handler.
   *  Not persisted — static reference data resolved at read time. */
  unit_volume?: number;
}

export interface IndustryProjectSnapshot {
  project: IndustryProject;
  tasks: IndustryTaskRecord[];
  jobs: IndustryJob[];
  materials: IndustryMaterialPlanRecord[];
  blueprints: IndustryBlueprintPoolRecord[];
  material_diff: IndustryMaterialDiff[];
}

export interface IndustryCoverageMaterialNeed {
  type_id: number;
  type_name?: string;
  required_qty: number;
}

export interface IndustryCoverageBlueprintNeed {
  blueprint_type_id: number;
  blueprint_name?: string;
  activity?: string;
  required_runs?: number;
}

export interface IndustryCoverageMaterialRow {
  type_id: number;
  type_name: string;
  required_qty: number;
  available_qty: number;
  missing_qty: number;
  coverage_pct: number;
  status: "covered" | "partial" | "missing" | string;
  /** Packaged m³ per unit, stamped from the SDE by the API on the way out
   *  (both the coverage endpoint and the project snapshot). Absent or zero
   *  when the SDE has no volume for the type. */
  unit_volume?: number;
  /** Plan-time unit price, when the caller knows it (the batch page does,
   *  from the committed material plan). Prices the "to buy" figure. */
  unit_cost_isk?: number;
}

export interface IndustryCoverageBlueprintRow {
  blueprint_type_id: number;
  blueprint_name: string;
  activity: string;
  required_runs: number;
  owned_qty: number;
  bpo_qty: number;
  bpc_qty: number;
  available_runs: number;
  best_me: number;
  best_te: number;
  coverage_pct: number;
  status: "ready" | "partial" | "missing" | string;
}

export interface IndustryCoverageAction {
  step: number;
  action:
    | "use_stock"
    | "buy_missing"
    | "use_blueprint"
    | "acquire_blueprint"
    | "start_jobs"
    | "resolve_blockers"
    | string;
  status: "ready" | "needed" | "partial" | "missing" | "blocked" | string;
  label: string;
  detail?: string;
  type_id?: number;
  type_name?: string;
  quantity?: number;
  required_qty?: number;
  available_qty?: number;
  missing_qty?: number;
  blocking: boolean;
}

export interface IndustryCoverageSummary {
  materials: number;
  materials_covered: number;
  materials_missing: number;
  required_units: number;
  available_units: number;
  missing_units: number;
  material_coverage_pct: number;
  blueprints: number;
  blueprints_ready: number;
  blueprints_missing: number;
  can_start_now: boolean;
}

export interface IndustryCoverageResult {
  summary: IndustryCoverageSummary;
  materials: IndustryCoverageMaterialRow[];
  blueprints: IndustryCoverageBlueprintRow[];
  actions: IndustryCoverageAction[];
  warnings?: string[];
}

// --- Portfolio P&L Types ---

export interface DailyPnLEntry {
  date: string;
  buy_total: number;
  sell_total: number;
  net_pnl: number;
  cumulative_pnl: number;
  drawdown_pct: number;
  transactions: number;
}

export interface PortfolioPnLStats {
  total_pnl: number;
  avg_daily_pnl: number;
  best_day_pnl: number;
  best_day_date: string;
  worst_day_pnl: number;
  worst_day_date: string;
  profitable_days: number;
  losing_days: number;
  total_days: number;
  win_rate: number;
  total_bought: number;
  total_sold: number;
  roi_percent: number;
  // Enhanced analytics
  sharpe_ratio: number;
  max_drawdown_pct: number;
  max_drawdown_isk: number;
  max_drawdown_days: number;
  calmar_ratio: number;
  profit_factor: number;
  avg_win: number;
  avg_loss: number;
  expectancy_per_trade: number;
  realized_trades: number;
  realized_quantity: number;
  open_positions: number;
  open_cost_basis: number;
  total_fees: number;
  total_taxes: number;
}

export interface StationPnL {
  location_id: number;
  location_name: string;
  total_bought: number;
  total_sold: number;
  net_pnl: number;
  transactions: number;
}

export interface ItemPnL {
  type_id: number;
  type_name: string;
  total_bought: number;
  total_sold: number;
  net_pnl: number;
  qty_bought: number;
  qty_sold: number;
  avg_buy_price: number;
  avg_sell_price: number;
  margin_percent: number;
  transactions: number;
}

/**
 * One row of the item leaderboard: realized profit for a type, split by how
 * the goods were acquired.
 *
 * `roi_percent` is null when the cost basis is zero — an unknown denominator,
 * which is not the same claim as a 0% return.
 */
export interface JournalLeaderboardRow {
  type_id: number;
  type_name: string;
  net_pnl: number;
  cost_basis: number;
  revenue: number;
  qty_sold: number;
  transactions: number;
  trade_pnl: number;
  trade_cost: number;
  manufacture_pnl: number;
  manufacture_cost: number;
  roi_percent: number | null;
}

export interface PortfolioSlotEfficiency {
  type_id: number;
  type_name: string;
  order_slots: number;
  active_orders: number;
  active_buy_orders: number;
  active_sell_orders: number;
  slot_source: string;
  realized_pnl: number;
  unrealized_pnl: number;
  total_pnl: number;
  turnover_isk: number;
  capital_tied_isk: number;
  open_cost_basis_isk: number;
  active_order_value_isk: number;
  buy_order_value_isk: number;
  sell_order_value_isk: number;
  isk_per_slot: number;
  pnl_per_slot: number;
  turnover_per_slot: number;
  capital_per_slot: number;
  avg_entry_price: number;
  avg_exit_price: number;
  fees_taxes_isk: number;
  trades: number;
  win_rate_pct: number;
  avg_holding_days: number;
  slot_efficiency_score: number;
  review: string;
}

export interface RealizedTrade {
  type_id: number;
  type_name: string;
  quantity: number;
  buy_transaction_id: number;
  sell_transaction_id: number;
  buy_date: string;
  sell_date: string;
  holding_days: number;
  buy_location_id: number;
  buy_location_name: string;
  sell_location_id: number;
  sell_location_name: string;
  buy_unit_price: number;
  sell_unit_price: number;
  buy_gross: number;
  sell_gross: number;
  buy_fee: number;
  sell_broker_fee: number;
  sell_tax: number;
  buy_total: number;
  sell_total: number;
  realized_pnl: number;
  margin_percent: number;
  unmatched?: boolean;
}

export interface OpenPosition {
  type_id: number;
  type_name: string;
  location_id: number;
  location_name: string;
  quantity: number;
  avg_cost: number;
  cost_basis: number;
  oldest_lot_date: string;
}

export interface MatchingCoverage {
  total_sell_qty: number;
  matched_sell_qty: number;
  unmatched_sell_qty: number;
  total_sell_value: number;
  matched_sell_value: number;
  unmatched_sell_value: number;
  match_rate_qty_pct: number;
  match_rate_value_pct: number;
}

export interface PortfolioSettings {
  lookback_days: number;
  sales_tax_percent: number;
  broker_fee_percent: number;
  ledger_limit: number;
  include_unmatched_sell: boolean;
}

export interface PortfolioPnL {
  daily_pnl: DailyPnLEntry[];
  summary: PortfolioPnLStats;
  top_items: ItemPnL[];
  top_stations: StationPnL[];
  ledger: RealizedTrade[];
  open_positions: OpenPosition[];
  slot_efficiency: PortfolioSlotEfficiency[];
  coverage: MatchingCoverage;
  settings: PortfolioSettings;
}

export interface EveLedgerSummary {
  wallet_isk: number;
  estimated_capital_isk: number;
  journal_income_isk: number;
  journal_outgoing_isk: number;
  journal_net_isk: number;
  trading_pnl_isk: number;
  trading_cashflow_isk: number;
  other_income_isk: number;
  other_outgoing_isk: number;
  other_net_isk: number;
  inventory_mtm_isk: number;
  inventory_cost_basis_isk: number;
  unrealized_pnl_isk: number;
  sell_orders_value_isk: number;
  buy_orders_value_isk: number;
  open_orders_value_isk: number;
  journal_entries: number;
  transaction_count: number;
  asset_types: number;
  asset_units: number;
  priced_asset_types: number;
  unpriced_asset_types: number;
  unpriced_asset_units: number;
}

export interface EveLedgerCurvePoint {
  period: string;
  start_date: string;
  end_date: string;
  income_isk: number;
  outgoing_isk: number;
  net_cashflow_isk: number;
  trading_pnl_isk: number;
  other_net_isk: number;
  capital_isk: number;
  journal_entries: number;
  transactions: number;
}

export interface EveLedgerCategory {
  key: string;
  label: string;
  income_isk: number;
  outgoing_isk: number;
  net_isk: number;
  entries: number;
  is_trading: boolean;
}

export interface EveLedgerInventoryItem {
  type_id: number;
  type_name: string;
  quantity: number;
  adjusted_price: number;
  market_value: number;
  cost_basis: number;
  unrealized_pnl: number;
  priced: boolean;
}

export interface EveLedgerSettings {
  lookback_days: number;
  sales_tax_percent: number;
  broker_fee_percent: number;
}

export interface EveLedgerArchiveInfo {
  enabled: boolean;
  source: string;
  characters: number;
  transaction_rows: number;
  journal_rows: number;
  transaction_turnover_isk: number;
  live_transaction_rows: number;
  live_journal_rows: number;
  oldest_transaction_date?: string;
  newest_transaction_date?: string;
  oldest_journal_date?: string;
  newest_journal_date?: string;
  last_transaction_sync?: string;
  last_journal_sync?: string;
  transaction_limit_hit: boolean;
  journal_limit_hit: boolean;
  archive_transaction_limit: number;
  archive_journal_limit: number;
  using_archive: boolean;
  using_live: boolean;
  archive_fallback_used: boolean;
  archive_coverage_days: number;
}

export interface EveLedgerDashboard {
  summary: EveLedgerSummary;
  daily: EveLedgerCurvePoint[];
  weekly: EveLedgerCurvePoint[];
  monthly: EveLedgerCurvePoint[];
  categories: EveLedgerCategory[];
  inventory: EveLedgerInventoryItem[];
  settings: EveLedgerSettings;
  archive: EveLedgerArchiveInfo;
  warnings?: string[];
  portfolio?: PortfolioPnL;
}

// --- Portfolio Optimizer Types ---

export interface AssetStats {
  type_id: number;
  type_name: string;
  avg_daily_pnl: number;
  volatility: number;
  sharpe_ratio: number;
  current_weight: number;
  total_invested: number;
  total_pnl: number;
  trading_days: number;
}

export interface FrontierPoint {
  risk: number;
  return: number;
}

export interface AllocationSuggestion {
  type_id: number;
  type_name: string;
  action: "increase" | "decrease" | "hold";
  current_pct: number;
  optimal_pct: number;
  delta_pct: number;
  reason: string;
}

export interface PortfolioCapital {
  wallet_isk: number;
  inventory_cost_isk: number;
  inventory_mark_isk: number;
  active_buy_order_isk: number;
  active_sell_order_isk: number;
  used_capital_isk: number;
  total_exposure_isk: number;
  estimated_equity_isk: number;
  free_capital_pct: number;
  locked_buy_pct: number;
  inventory_pct: number;
  sell_backlog_pct: number;
  concentration_hhi: number;
  top_exposure_pct: number;
  risk_score: number;
  risk_level: string;
  warnings?: string[];
}

export interface PortfolioPositionRisk {
  type_id: number;
  type_name: string;
  inventory_qty: number;
  asset_qty?: number;
  asset_backed?: boolean;
  inventory_cost_isk: number;
  inventory_mark_isk: number;
  inventory_source?: string;
  unrealized_pnl: number;
  unrealized_roi_pct: number;
  active_buy_qty: number;
  active_buy_isk: number;
  active_sell_qty: number;
  active_sell_isk: number;
  recent_sell_qty: number;
  avg_daily_sell_qty: number;
  days_to_liquidate: number;
  realized_pnl: number;
  avg_daily_pnl: number;
  trading_days: number;
  exposure_isk: number;
  exposure_pct: number;
  target_pct: number;
  delta_pct: number;
  concentration_risk: number;
  liquidity_risk: number;
  backlog_risk: number;
  loss_risk: number;
  stale_risk: number;
  risk_score: number;
  risk_level: string;
  action: "increase" | "hold" | "reduce" | "liquidate" | "pause_buy" | string;
  reason: string;
  max_capital_isk: number;
  suggested_buy_isk: number;
  suggested_sell_isk: number;
  mark_price: number;
  mark_price_source: string;
  oldest_inventory_date: string;
}

export interface PortfolioOptimization {
  assets: AssetStats[];
  correlation_matrix: number[][];
  current_weights: number[];
  optimal_weights: number[];
  min_var_weights: number[];
  efficient_frontier: FrontierPoint[];
  diversification_ratio: number;
  current_sharpe: number;
  optimal_sharpe: number;
  min_var_sharpe: number;
  hhi: number;
  suggestions: AllocationSuggestion[];
  optimizer_ready?: boolean;
  diagnostic?: OptimizerDiagnostic | null;
  capital?: PortfolioCapital;
  position_risks?: PortfolioPositionRisk[];
  warnings?: string[];
}

export interface DiagnosticItem {
  type_id: number;
  type_name: string;
  trading_days: number;
  transactions: number;
}

export interface OptimizerDiagnostic {
  total_transactions: number;
  within_lookback: number;
  unique_days: number;
  unique_items: number;
  qualified_items: number;
  min_days_required: number;
  top_items: DiagnosticItem[];
}

// --- Demand / War Tracker Types ---

export interface DemandRegion {
  region_id: number;
  region_name: string;
  hot_score: number;
  status: "war" | "conflict" | "elevated" | "normal";
  kills_today: number;
  kills_baseline: number;
  isk_destroyed: number;
  active_players: number;
  top_ships: string[];
  updated_at?: string;
}

export interface DemandRegionsResponse {
  regions: DemandRegion[];
  count: number;
  cache_age_minutes: number;
  stale: boolean;
}

export interface HotZonesResponse {
  hot_zones: DemandRegion[];
  count: number;
  from_cache: boolean;
}

export interface DemandRegionResponse {
  region: DemandRegion;
  from_cache: boolean;
}

export interface TradeOpportunity {
  type_id: number;
  type_name: string;
  category: "ship" | "module" | "ammo" | "drone";
  kills_per_day: number;
  jita_price: number;
  region_price: number;
  profit_per_unit: number;
  profit_percent: number;
  daily_volume: number;
  daily_profit: number;
  jita_volume: number;
  region_volume: number;
  data_source?: "killmail" | "static";
  volume?: number;
}

export interface RegionOpportunities {
  region_id: number;
  region_name: string;
  status: string;
  hot_score: number;
  security_class: "highsec" | "lowsec" | "nullsec";
  security_blocks: ("high" | "low" | "null")[];
  jumps_from_jita: number;
  main_system: string;
  ships: TradeOpportunity[];
  modules: TradeOpportunity[];
  ammo: TradeOpportunity[];
  total_potential: number;
}

// --- PLEX+ Types ---

export interface PLEXGlobalPrice {
  buy_price: number;
  sell_price: number;
  spread: number;
  spread_pct: number;
  volume_24h: number;
  buy_orders: number;
  sell_orders: number;
  percentile_90d: number;
}

export interface ArbitragePath {
  name: string;
  type: "nes_sell" | "nes_process" | "market_process" | "spread";
  plex_cost: number;
  cost_isk: number;
  revenue_gross: number;
  revenue_isk: number;
  profit_isk: number;
  roi: number;
  viable: boolean;
  no_data: boolean;
  detail: string;
  break_even_plex: number;
  est_minutes: number;
  isk_per_hour: number;
  slippage_pct: number;
  adjusted_profit_isk: number;
}

export interface SPFarmResult {
  omega_cost_plex: number;
  omega_cost_isk: number;
  extractors_per_month: number;
  extractor_cost_plex: number;
  extractor_cost_isk: number;
  extractor_buy_price: number;
  extractor_sell_price: number;
  total_cost_isk: number;
  injectors_produced: number;
  injector_sell_price: number;
  injector_buy_price: number;
  revenue_isk: number;
  profit_isk: number;
  profit_per_day: number;
  roi: number;
  viable: boolean;
  extractors_plus5: number;
  profit_plus5: number;
  profit_per_day_plus5: number;
  roi_plus5: number;
  // Startup & multi-char
  startup_sp: number;
  startup_train_days: number;
  startup_cost_isk: number;
  payback_days: number;
  mptc_cost_plex: number;
  mptc_cost_isk: number;
  // Omega ISK value
  omega_isk_value: number;
  plex_unit_price: number;
  // Instant sell alternative
  instant_sell_revenue_isk: number;
  instant_sell_profit_isk: number;
  instant_sell_roi: number;
  instant_sell_profit_plus5: number;
  instant_sell_roi_plus5: number;
  break_even_plex: number;
}

export interface PLEXIndicators {
  sma7: number;
  sma30: number;
  bollinger_upper: number;
  bollinger_middle: number;
  bollinger_lower: number;
  rsi: number;
  change_24h: number;
  change_7d: number;
  change_30d: number;
  avg_volume_30d: number;
  volume_today: number;
  volume_sigma: number;
  ccp_sale_signal: boolean;
  volatility_20d: number;
  vol_regime: "low" | "medium" | "high" | "";
}

export interface PLEXSignal {
  action: "BUY" | "SELL" | "HOLD";
  confidence: number;
  reasons: string[];
}

export interface PricePoint {
  date: string;
  average: number;
  high: number;
  low: number;
  volume: number;
}

export interface ChartOverlayPoint {
  date: string;
  value: number;
}

export interface ChartOverlays {
  sma7?: ChartOverlayPoint[];
  sma30?: ChartOverlayPoint[];
  bollinger_upper?: ChartOverlayPoint[];
  bollinger_lower?: ChartOverlayPoint[];
}

export interface ArbHistoryPoint {
  date: string;
  profit_isk: number;
  roi: number;
}

export interface ArbHistoryData {
  extractor_nes?: ArbHistoryPoint[];
  sp_chain_nes?: ArbHistoryPoint[];
  mptc_nes?: ArbHistoryPoint[];
  sp_farm_profit?: ArbHistoryPoint[];
}

export interface DepthSummary {
  total_volume: number;
  best_price: number;
  worst_price: number;
  levels: number;
}

export interface MarketDepthInfo {
  plex_sell_depth_5: DepthSummary;
  extractor_sell_qty: number;
  extractor_buy_qty: number;
  injector_sell_qty: number;
  injector_buy_qty: number;
  mptc_sell_qty: number;
  mptc_buy_qty: number;
  extractor_fill_hours: number;
  injector_fill_hours: number;
  mptc_fill_hours: number;
  plex_fill_hours: number;
}

export interface InjectionTier {
  label: string;
  sp_received: number;
  isk_per_sp: number;
  efficiency: number;
}

export interface OmegaComparison {
  plex_needed: number;
  total_isk: number;
  real_money_usd: number;
  isk_per_usd: number;
}

export interface CrossHubArbitrage {
  item_name: string;
  type_id: number;
  best_hub: string;
  best_price: number;
  jita_price: number;
  diff_pct: number;
  profit_isk: number;
  viable: boolean;
}

export interface PLEXDashboard {
  plex_price: PLEXGlobalPrice;
  arbitrage: ArbitragePath[];
  sp_farm: SPFarmResult;
  indicators: PLEXIndicators | null;
  chart_overlays?: ChartOverlays | null;
  arb_history?: ArbHistoryData | null;
  market_depth?: MarketDepthInfo | null;
  signal: PLEXSignal;
  history: PricePoint[];
  injection_tiers?: InjectionTier[] | null;
  omega_comparison?: OmegaComparison | null;
  cross_hub?: CrossHubArbitrage[] | null;
}

// ============================================================
// Corporation types
// ============================================================

export interface CharacterRoles {
  roles: string[];
  is_director: boolean;
  corporation_id: number;
}

export interface CorpWalletDivision {
  division: number;
  name: string;
  balance: number;
}

export interface IncomeSource {
  category: string;
  label: string;
  amount: number;
  percent: number;
}

export interface DailyPnLEntry {
  date: string;
  revenue: number;
  expenses: number;
  net_income: number;
  cumulative: number;
  transactions: number;
}

export interface MemberContribution {
  character_id: number;
  name: string;
  total_isk: number;
  category: string;
  is_online: boolean;
}

export interface MemberSummary {
  total_members: number;
  active_last_7d: number;
  active_last_30d: number;
  inactive_30d: number;
  miners: number;
  ratters: number;
  traders: number;
  industrialists: number;
  pvpers: number;
  other: number;
}

export interface ProductEntry {
  type_id: number;
  type_name: string;
  runs: number;
  jobs: number;
  estimated_isk?: number;
}

export interface OreEntry {
  type_id: number;
  type_name: string;
  quantity: number;
  estimated_isk?: number;
}

export interface IndustrySummary {
  active_jobs: number;
  completed_jobs_30d: number;
  production_value: number;
  top_products: ProductEntry[];
}

export interface MiningSummary {
  total_volume_30d: number;
  estimated_isk: number;
  active_miners: number;
  top_ores: OreEntry[];
}

export interface MarketSummary {
  active_buy_orders: number;
  active_sell_orders: number;
  total_buy_value: number;
  total_sell_value: number;
  unique_traders: number;
}

export interface CorpJournalEntry {
  id: number;
  date: string;
  ref_type: string;
  amount: number;
  balance: number;
  description: string;
  first_party_id: number;
  first_party_name: string;
  second_party_id: number;
  second_party_name: string;
}

export interface CorpMember {
  character_id: number;
  name: string;
  last_login: string;
  logoff_date: string;
  ship_type_id: number;
  ship_name: string;
  location_id: number;
  system_id: number;
  system_name: string;
}

export interface CorpMarketOrderDetail {
  order_id: number;
  character_id: number;
  character_name: string;
  type_id: number;
  type_name: string;
  price: number;
  volume_remain: number;
  volume_total: number;
  is_buy_order: boolean;
  location_id: number;
  location_name: string;
  issued: string;
  duration: number;
  region_id: number;
}

export interface CorpIndustryJob {
  job_id: number;
  installer_id: number;
  installer_name: string;
  activity: string;
  blueprint_type_id: number;
  product_type_id: number;
  product_name: string;
  status: string;
  runs: number;
  start_date: string;
  end_date: string;
  location_id: number;
  location_name: string;
}

export interface CorpMiningEntry {
  character_id: number;
  character_name: string;
  date: string;
  type_id: number;
  type_name: string;
  quantity: number;
}

export interface CorpDashboard {
  info: {
    corporation_id: number;
    name: string;
    ticker: string;
    member_count: number;
  };
  is_demo: boolean;
  wallets: CorpWalletDivision[];
  total_balance: number;
  revenue_30d: number;
  expenses_30d: number;
  net_income_30d: number;
  revenue_7d: number;
  expenses_7d: number;
  net_income_7d: number;
  income_by_source: IncomeSource[];
  daily_pnl: DailyPnLEntry[];
  top_contributors: MemberContribution[];
  member_summary: MemberSummary;
  industry_summary: IndustrySummary;
  mining_summary: MiningSummary;
  market_summary: MarketSummary;
}

export interface SystemDanger {
  SystemID: number;
  SystemName: string;
  Security: number;
  KillsTotal: number;
  DangerLevel: "green" | "yellow" | "red";
  IsSmartbomb: boolean;
  IsInterdictor: boolean;
  TotalISK: number;
}

export interface KillSummary {
  KillmailID: number;
  VictimShip: string;
  AttackerShips: string[];
  Corporations: string[];
  AttackerCount: number;
  ISKValue: number;
  KillTime: string;
  ZKBLink: string;
  IsSmartbomb: boolean;
  IsInterdictor: boolean;
}

export interface RouteSafetySummary {
  key: string;
  danger: "green" | "yellow" | "red";
  kills: number;
  totalISK: number;
}

export type RouteState =
  | { status: "loading" }
  | { status: "unknown"; reason: "missing" | "error" }
  | {
      status: "summary";
      danger: "green" | "yellow" | "red";
      kills: number;
      totalISK: number;
    }
  | {
      status: "full";
      danger: "green" | "yellow" | "red";
      kills: number;
      totalISK: number;
      systems: SystemDanger[];
    };

// --- Today: the ranked work order -------------------------------------
//
// Mirrors internal/engine/today.go. Two figures per action on purpose:
// expected_isk_7d is the median view and is only ever displayed, while
// downside_isk_7d is the realistic-bad view the queue is actually ranked on.
// Reading the first as "what this is worth" is the mistake the split exists
// to prevent.

export type TodayActionKind =
  | "reprice"
  | "cancel"
  | "buy"
  | "list"
  | "deliver"
  | "pi_restart";

/** proven/likely reach the queue; unproven/avoid go to `not_advised`. */
export type TodayGrade = "proven" | "likely" | "unproven" | "avoid";

export type TodayUrgency = "now" | "today" | "soon";

export interface TodayDeepLink {
  tab: string;
  type_id?: number;
  station_id?: number;
  order_id?: number;
}

export interface TodayReliability {
  grade: TodayGrade;
  score: number;
  /** Realized over expected on your own record. 0 means no record exists,
   *  which is not the same as a record of zero. */
  reality_ratio?: number;
  sample_trades: number;
  realized_isk: number;
  win_rate_pct?: number;
  /** Which ceiling decided the quantity, so the number is explained. */
  caps?: string[];
  /** Why this is not advised. Non-empty exactly when the grade is not
   *  proven/likely. */
  blockers?: string[];
  evidence: string;
}

export interface TodayAction {
  id: string;
  kind: TodayActionKind;
  urgency: TodayUrgency;

  type_id?: number;
  type_name?: string;
  category_id?: number;
  location_id?: number;
  location_name?: string;

  character_id?: number;
  character_name?: string;
  /** True when one of your characters is already docked where this happens. */
  here: boolean;

  headline: string;
  why: string;

  current_price?: number;
  /** Already on EVE's 4-significant-digit grid — paste it verbatim. */
  paste_price?: number;
  price_step?: number;
  quantity?: number;
  capital_isk?: number;

  expected_isk_7d: number;
  downside_isk_7d: number;
  /** Capital exposed if this goes wrong. */
  at_risk_isk: number;

  grade: TodayGrade;
  reliability: TodayReliability;

  est_seconds: number;
  risk_adjusted_isk_per_minute: number;

  cumulative_seconds: number;
  in_budget: boolean;

  deadline?: string;
  timing_note?: string;

  deep_link: TodayDeepLink;

  done: boolean;
  skipped: boolean;
}

export interface TodayCapital {
  wallet_isk: number;
  buy_order_isk: number;
  inventory_isk: number;
  sell_order_isk: number;
  total_isk: number;
  idle_pct: number;
  idle_cost_isk_per_day: number;
  verdict: string;
}

export interface TodayPerformance {
  realized_today_isk: number;
  avg_7d_isk_per_day: number;
  avg_30d_isk_per_day: number;
  return_pct_per_day: number;
  /** False when the rate is a default rather than an observation. */
  measured: boolean;
}

export interface TodayOption {
  id: string;
  kind: "station_flips" | "build" | "pi" | "cash" | string;
  label: string;
  detail: string;
  capital_isk: number;
  expected_isk_per_day: number;
  downside_isk_per_day: number;
  return_pct_per_day: number;
  setup_seconds: number;
  grade: TodayGrade;
  action_count: number;
  deep_link: TodayDeepLink;
}

export type TodayBatchKind = "multibuy" | "reprice_list" | "waypoint";

export interface TodayBatchItem {
  type_id: number;
  type_name: string;
  quantity: number;
  price?: number;
}

export interface TodayBatch {
  id: string;
  kind: TodayBatchKind;
  label: string;
  items?: TodayBatchItem[];
  destination_id?: number;
  destination_system_id?: number;
  destination_name?: string;
  total_capital_isk: number;
  expected_isk_7d: number;
  downside_isk_7d: number;
}

export interface TodayTiming {
  /** 0 = Sunday, -1 = unknown. */
  best_weekday: number;
  best_multiplier?: number;
  today_multiplier?: number;
  note?: string;
}

export interface TodayBudget {
  budget_seconds: number;
  planned_seconds: number;
  in_budget_count: number;
  total_count: number;
  in_budget_isk_7d: number;
  beyond_isk_7d: number;
}

/** A holding parked behind a target price. Not an action - there is nothing
 *  to do about it today - but visible so held stock is not silently absent. */
export interface TodayWaitingRow {
  type_id: number;
  type_name: string;
  qty: number;
  reserved_qty?: number;
  target_price: number;
  market_price: number;
  target_progress_pct: number;
  target_percentile?: number;
  /** What waiting is worth if the target is reached. */
  upside_isk: number;
  deep_link: TodayDeepLink;
}

export interface TodayPlan {
  generated_at: string;
  capital: TodayCapital;
  performance: TodayPerformance;
  actions: TodayAction[];
  not_advised: TodayAction[];
  options: TodayOption[];
  waiting: TodayWaitingRow[];
  batches: TodayBatch[];
  timing: TodayTiming;
  budget: TodayBudget;
  warnings?: string[];
}

export interface TodayPlanEnvelope {
  plan: TodayPlan | null;
  generated_at?: string;
  age_seconds: number;
  stale: boolean;
  /** The server's own staleness threshold, so the frontend does not keep a
   *  second copy of the number. */
  stale_after_seconds: number;
}

export type TodayActionStateMode = "done" | "skip" | "clear";

/** What the plan promised at the moment of acting. Sent with the mark because
 *  the plan is replaced on the next refresh and the projection is then gone. */
export interface TodayActionStatePayload {
  action_id: string;
  mode: TodayActionStateMode;
  kind?: string;
  type_id?: number;
  grade?: string;
  projected_isk?: number;
  quantity?: number;
  price?: number;
}

// --- Accumulate: items near the bottom of their own year ---------------
//
// Mirrors internal/engine/accumulate.go. The inverse of every other scan:
// instead of a spread right now, this asks where one price sits across a year,
// and refuses unless the item is also liquid enough to exit and has a history
// of dips that actually recovered.

export interface AccumulateRow {
  type_id: number;
  type_name: string;
  category_id?: number;
  category_name?: string;

  best_sell: number;
  best_buy: number;
  /** 0 = cheapest it has been all year, 100 = dearest. */
  current_percentile: number;
  year_low: number;
  year_high: number;
  year_median: number;
  /** How far below the qualifying window's median the entry price sits. On a
   *  rejected row this is measured against the year, since no window
   *  qualified. */
  discount_pct: number;

  /** The same price read against several spans, ascending, the year last. The
   *  disagreement between them is the point: cheap on all four is a market that
   *  has repriced, cheap only on thirty days is a dip that may be a knife. */
  window_percentiles?: AccumulateWindow[];
  /** The span that admitted the row and supplied its target. */
  qualifying_window_days?: number;

  /** The conservative exit: the lowest median among the spans it is cheap
   *  against, never the peak. */
  target_price: number;
  /** Net of the fees paid on the way out. */
  upside_pct: number;
  upside_isk_per_unit: number;

  /** Typical bid-ask gap from stored order books. Mirrors engine.SpreadProfile. */
  spread: SpreadProfile;
  /**
   * The same round trip priced as a maker -- buy order at the bid, sell order
   * at the ask -- instead of the headline's ask-in / mid-out mix. Only
   * meaningful when `upside_maker_known`; absent means unmeasured, not zero.
   */
  upside_maker_pct?: number;
  upside_maker_known?: boolean;

  /** "history" when dips in this item have measurably recovered before. */
  recovery_basis: string;
  recovery_reason?: string;
  recovery_days: number;
  recovery_episodes: number;
  /** Chance of reaching target_price within 90 days and the average days tied
   *  up, from past days priced like today. Absent in sweeps stored earlier. */
  climb_basis?: "history" | "none";
  climb_chance_pct?: number;
  expected_wait_days?: number;
  long_hold?: boolean;
  trend_pct_day: number;

  avg_daily_volume: number;
  avg_daily_isk: number;
  days_to_unwind: number;

  suggested_qty: number;
  capital_isk: number;
  expected_isk: number;

  grade: TodayGrade;
  why: string;
  blockers?: string[];
  /** Ranks accepted rows by evidence and cheapness, not by ISK. */
  score: number;
}

/** One span's view of the same price. `basis` rides along so a span with too
 *  little history reads as unmeasured rather than as a zeroth percentile --
 *  which would be the strongest possible buy signal built out of nothing. */
export interface AccumulateWindow {
  window_days: number;
  basis: string;
  current_percentile: number;
  p50: number;
  min: number;
  qualifies?: boolean;
}

export interface AccumulateSummary {
  region_id: number;
  generated_at: string;
  examined: number;
  accepted: number;
  // One counter per gate. Renaming these without updating this file is what
  // crashed the tab: TypeScript kept accepting reads of fields the server no
  // longer sent, and formatNumber(undefined) throws.
  rejected_thin: number;
  rejected_not_cheap: number;
  rejected_thin_upside: number;
  rejected_declining: number;
  rejected_no_record: number;
  rejected_no_data: number;
  rejected_suspect: number;
  total_capital_isk: number;
  total_expected_isk: number;
}

export interface AccumulateResult {
  summary: AccumulateSummary;
  rows: AccumulateRow[];
  /** A bounded sample of what was turned away and why, so a short list does
   *  not look like a broken scan. */
  rejected?: AccumulateRow[];
  warnings?: string[];
}

export interface AccumulateEnvelope {
  result: AccumulateResult | null;
  generated_at?: string;
  region_id: number;
  age_seconds: number;
  stale: boolean;
}

// ---- ISK/h (internal/engine/income_rate.go, internal/db/income_sessions.go) ----

export interface IncomeCategory {
  ref_type: string;
  amount: number;
  count: number;
}

export interface IncomeItemDelta {
  type_id: number;
  type_name: string;
  delta: number;
  unit_price: number;
  value: number;
  priced: boolean;
}

export interface IncomeRate {
  mode: "session" | "journal";
  started_at: string;
  as_of: string;
  elapsed_hours: number;
  wallet_delta: number;
  journal_income: number;
  journal_spend: number;
  categories: IncomeCategory[];
  items_gained: number;
  items_lost: number;
  items_net: number;
  items: IncomeItemDelta[];
  items_truncated?: number;
  unpriced_types: number;
  net_isk: number;
  isk_per_hour: number;
}

export interface IncomeSessionSummary {
  elapsed_hours: number;
  wallet_delta: number;
  items_net: number;
  net_isk: number;
  isk_per_hour: number;
}

export interface IncomeSession {
  id: number;
  scope: string;
  character_ids: number[];
  started_at: string;
  ended_at?: string;
  summary?: IncomeSessionSummary;
}

export interface IncomeRateResponse {
  session: IncomeSession | null;
  rate: IncomeRate | null;
  /** When ESI last rebuilt the oldest asset list read; loot after this is not counted yet. */
  assets_as_of?: string;
  warnings?: string[];
}

export interface IncomeOnlineCharacter {
  character_id: number;
  character_name: string;
  status: "online" | "offline" | "missing_scope" | "unknown";
  last_login?: string;
  last_logout?: string;
}

// --- Net worth: the one "what I'm worth" figure (internal/engine/networth.go)

export interface NetWorthHolder {
  kind: "character" | "corporation";
  id: number;
  name: string;
  included: boolean;
  wallet_isk: number;
  assets_isk: number;
  sell_orders_isk: number;
  buy_escrow_isk: number;
  total_isk: number;
  priced_types: number;
  unpriced_types: number;
  error?: string;
}

export interface NetWorthBreakdown {
  wallets_isk: number;
  assets_isk: number;
  sell_orders_isk: number;
  buy_escrow_isk: number;
}

export interface NetWorthAsset {
  type_id: number;
  type_name: string;
  quantity: number;
  value_isk: number;
}

export interface NetWorth {
  total_isk: number;
  breakdown: NetWorthBreakdown;
  holders: NetWorthHolder[];
  top_assets: NetWorthAsset[];
  priced_types: number;
  unpriced_types: number;
}

export interface NetWorthResponse {
  /** fresh: just fetched from ESI; stored: the latest snapshot; empty: none yet. */
  status: "fresh" | "stored" | "empty";
  as_of?: string;
  networth?: NetWorth;
  history: { date: string; total_isk: number }[];
  excluded_corporation_ids: number[];
  warnings?: string[];
}

// ── Automatic step tracking from EVE industry jobs ──────────────────────
// Mirrors internal/api/industry_tracking.go.

export type IndustryTrackingMode = "auto" | "manual";

export interface IndustryTrackedJob {
  job_id: number;
  character_id: number;
  corporation_id: number;
  activity_id: number;
  blueprint_type_id: number;
  product_type_id: number;
  runs: number;
  successful_runs: number;
  /** ESI status: active | paused | ready | delivered | cancelled | reverted */
  status: string;
  facility_id: number;
  start_date: string;
  end_date: string;
  completed_date: string;
  character_name?: string;
  product_name?: string;
  /** For a linked job: who linked it. */
  source?: "auto" | "manual";
  /** Marked by the user as belonging to no step. */
  ignored?: boolean;
  /** In the unmatched list: the step (and batch) it counts toward instead. */
  task_id?: number;
  project_id?: number;
}

export interface IndustryTrackedTask {
  task_id: number;
  tracking: IndustryTrackingMode;
  linked_runs: number;
  done_runs: number;
  running: number;
  next_end?: string;
  last_end?: string;
  jobs: IndustryTrackedJob[];
}

export interface IndustryProjectTracking {
  tasks: IndustryTrackedTask[];
  unmatched: IndustryTrackedJob[];
  synced_at: string;
  errors: string;
}

// --- Capital review (GET /api/auth/capital/review) ---

export type CapitalVerdict = "target_met" | "decline" | "sell" | "hold" | "review" | "no_price" | "kept";

export interface CapitalLocation {
  qty: number;
  location_name: string;
  container_name?: string;
  flag?: string;
  character_name?: string;
}

export interface CapitalReviewRow {
  type_id: number;
  type_name: string;
  qty: number;
  tradeable_qty: number;
  listed_qty: number;
  kept_qty: number;
  untracked_qty?: number;
  kept_note?: string;
  kept_value_isk: number;
  /** Units that are your own assembled ships or fitted to/carried in one. */
  in_use_qty?: number;
  in_use_value_isk?: number;
  locations?: CapitalLocation[];
  cost_basis: number;
  days_held: number;
  market_price: number;
  value_now_isk: number;
  unrealized_isk: number;
  carry_isk_per_day: number;
  carry_so_far_isk: number;
  avg_daily_volume: number;
  /** -1 when unknown */
  days_to_exit: number;
  illiquid: boolean;
  history_basis: string;
  price_percentile: number;
  year_median_price: number;
  year_low_price: number;
  year_high_price: number;
  trend_pct_day: number;
  declining: boolean;
  reverts: boolean;
  recovery_episodes: number;
  recovery_median_days: number;
  expected_price: number;
  expected_basis: "target" | "median" | "none";
  wait_days: number;
  /** "none": no record to say how likely or how long; wait_days is then 0. */
  climb_basis: "history" | "none";
  climb_chance_pct: number;
  climb_median_days: number;
  /** Days of waiting after which carry has eaten the whole upside. */
  break_even_days: number;
  /** A hold expected to tie the ISK up for more than 30 days. */
  long_hold: boolean;
  upside_isk: number;
  hold_value_isk: number;
  target_price?: number;
  verdict: CapitalVerdict;
  reason: string;
}

export interface CapitalReviewSummary {
  wallet_isk: number;
  buy_order_isk: number;
  holdings_isk: number;
  kept_isk: number;
  in_use_isk?: number;
  sell_order_isk: number;
  total_isk: number;
  hurdle_pct_day: number;
  hurdle_basis: "measured" | "default" | "override";
  carry_isk_per_day: number;
  freeable_isk: number;
  freeable_carry_isk_per_day: number;
  illiquid_isk: number;
  long_hold_isk?: number;
  verdict_counts: Partial<Record<CapitalVerdict, number>>;
}

export interface CapitalReviewResponse {
  summary: CapitalReviewSummary;
  rows: CapitalReviewRow[];
  warnings?: string[];
  generated_at: string;
}

// --- Advisor chat (POST /api/auth/advisor/chat, NDJSON) ---

export interface AdvisorToolEvent {
  type: "tool";
  name: string;
  args?: string;
  summary: string;
}

export interface AdvisorAnswer {
  type: "answer";
  content: string;
  model?: string;
  tools_used: string[];
}

export interface AdvisorChatRequest {
  provider: string;
  base_url: string;
  api_key: string;
  model: string;
  temperature: number;
  max_tokens: number;
  user_message: string;
  history: Array<{ role: "user" | "assistant"; content: string }>;
  character_id?: number;
  all_scope?: boolean;
}

export interface AccessToken {
  id: string;
  name: string;
  prefix: string;
  created_at: string;
  last_used_at: string;
}

/** Stored result of a suggestion sweep (builds, routes, news). */
export interface AdvisorRunEnvelope<T> {
  result: T | null;
  generated_at?: string;
  age_seconds: number;
  stale: boolean;
}

/** One material of a suggested batch and where to get it. */
export interface BuildSourcing {
  type_id: number;
  type_name: string;
  qty: number;
  from_stock: number;
  /** Part of from_stock that is not near the build system. */
  stock_far: number;
  to_buy: number;
  source: "stock" | "near" | "hub";
  buy_cost: number;
  /** 0 when the nearby market cannot supply it. */
  near_cost: number;
  /** Delivered, hauling included. 0 when the hub cannot supply it. */
  hub_cost: number;
  volume_m3: number;
  stock_value: number;
}

export interface BuildSuggestion {
  key: string;
  product_type_id: number;
  product_name: string;
  runs: number;
  units: number;
  revenue: number;
  /** Cash plus owned materials at market value. */
  total_cost: number;
  cash_needed: number;
  stock_value: number;
  other_cost: number;
  haul_cost: number;
  profit: number;
  return_pct: number;
  owned_pct: number;
  ready_now: boolean;
  profit_all_near: number;
  all_near_possible: boolean;
  profit_all_hub: number;
  all_hub_possible: boolean;
  hub_trip_saves: number;
  hub_trip_m3: number;
  stock_fetch_m3: number;
  product_m3: number;
  build_days: number;
  sell_days: number;
  on_hand: number;
  profit_per_day: number;
  materials: BuildSourcing[];
  /** The scanner row behind it, which is what creating a batch needs. */
  scan: ProfitableScanRow;
}

export interface BuildSuggestResult {
  generated_at: string;
  build_system: string;
  hub_system: string;
  hub_jumps: number;
  near_jumps: number;
  near_compared: boolean;
  haul_isk_per_m3_jump: number;
  considered: number;
  rows: BuildSuggestion[];
  warnings: string[];
}

export interface BuildSuggestRequest {
  scan: ProfitableScanRequest;
  near_jumps?: number;
  max_capital?: number;
  sell_days?: number;
  haul_isk_per_m3_jump?: number;
}

/** One item to buy for a trip and how to sell it at the other end. */
export interface HaulLine {
  type_id: number;
  type_name: string;
  qty: number;
  sell: "instant" | "list";
  buy_cost: number;
  max_buy_price: number;
  min_sell_price: number;
  profit: number;
  return_pct: number;
  m3: number;
  sell_days: number;
  buyers: number;
}

export interface HaulTrip {
  from: string;
  to: string;
  lines: HaulLine[];
  jumps: number;
  minutes: number;
  buy_cost: number;
  profit: number;
  instant_profit: number;
  m3: number;
  isk_per_hour: number;
  sell_days: number;
  bait_skipped: number;
  back_profit: number;
  round_isk_per_hour: number;
  worth_it: boolean;
  dangerous_systems: string[];
  danger_checked: boolean;
  passes_low_sec: boolean;
  share_paid_on_arrival: number;
}

export interface HaulSuggestResult {
  generated_at: string;
  cargo_m3: number;
  max_capital: number;
  minutes_per_jump: number;
  sell_days: number;
  min_isk_per_hour: number;
  rows: HaulTrip[];
  warnings: string[];
}

export interface HaulSuggestRequest {
  hubs: string[];
  cargo_m3: number;
  max_capital: number;
  minutes_per_jump: number;
  sell_days: number;
  min_isk_per_hour: number;
  allow_low_sec: boolean;
}

export type NewsEffect = "stronger" | "weaker" | "changed" | "supply" | "new";

/** One item named in a patch note, dev blog or news post. */
export interface NewsWatchRow {
  /** 0 when the item is not in the local item data yet. */
  type_id: number;
  name: string;
  effect: NewsEffect;
  quotes: string[];
  date: string;
  upcoming: boolean;
  kind: string;
  title: string;
  link: string;
  guess: string;
  price_before: number;
  price_now: number;
  moved_pct: number;
  units_per_day: number;
  priced: boolean;
  buildable: boolean;
}

export interface NewsWatchResult {
  generated_at: string;
  days: number;
  rows: NewsWatchRow[];
  posts: { title: string; link: string; kind: string; published: string }[];
  warnings: string[];
}
