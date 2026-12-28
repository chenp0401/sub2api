package service

import "context"

// tappoUserSubExtrasFiller 由 repository 的订阅仓储实现（原生 SQL）：批量补齐 Fable 周用量、
// 分组 Fable 周限额与共享 5h 快照。单独定义避免改动上游大接口。
type tappoUserSubExtrasFiller interface {
	TappoFillUserSubscriptionExtras(ctx context.Context, subs []*UserSubscription) error
}

func (s *SubscriptionService) tappoFillUserExtras(ctx context.Context, subs []UserSubscription) {
	if s == nil || len(subs) == 0 {
		return
	}
	ptrs := make([]*UserSubscription, len(subs))
	for i := range subs {
		ptrs[i] = &subs[i]
	}
	s.tappoFillUserExtrasPtrs(ctx, ptrs)
}

func (s *SubscriptionService) tappoFillUserExtrasPtrs(ctx context.Context, subs []*UserSubscription) {
	if s == nil || s.userSubRepo == nil || len(subs) == 0 {
		return
	}
	filler, ok := s.userSubRepo.(tappoUserSubExtrasFiller)
	if !ok {
		return
	}
	_ = filler.TappoFillUserSubscriptionExtras(ctx, subs)
}
