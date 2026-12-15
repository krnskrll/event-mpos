import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/network/api_client.dart';
import '../../core/network/api_failure.dart';

final qrisRepositoryProvider = Provider((ref) => QrisRepository(ref.watch(dioProvider)));

/// A QRIS Dynamic QR as the server reports it. Only the server's PAID counts.
class Qris {
  Qris.fromJson(Map<String, dynamic> j)
    : id = j['paymentId'],
      status = j['status'],
      amount = (j['amount'] as num).toDouble(),
      qrContent = j['qrContent'],
      expiresAt = DateTime.parse(j['expiresAt']),
      reference = j['reference'],
      issuer = j['issuer'];

  final String id;
  final String status; // PENDING | PAID | EXPIRED | CANCELLED
  final double amount;
  final String? qrContent;
  final DateTime expiresAt;
  final String? reference;
  final String? issuer;

  bool get paid => status == 'PAID';
  bool get pending => status == 'PENDING';
}

class QrisRepository {
  QrisRepository(this._dio);

  final Dio _dio;

  /// Asks the server for a QR for this order (the same body the order upload sends).
  Future<Qris> create(String eventId, Map<String, dynamic> order) =>
      _call(() => _dio.post('api/me/events/$eventId/payments/qris', data: order));

  Future<Qris> status(String id) => _call(() => _dio.get('api/me/payments/$id'));

  /// Ganti metode: switches the QR off; it may come back PAID if the customer just paid.
  Future<Qris> cancel(String id) => _call(() => _dio.post('api/me/payments/$id/cancel'));

  Future<Qris> _call(Future<Response> Function() send) async {
    try {
      return Qris.fromJson((await send()).data);
    } on DioException catch (e) {
      throw ApiFailure.from(e, 'QRIS');
    }
  }
}
