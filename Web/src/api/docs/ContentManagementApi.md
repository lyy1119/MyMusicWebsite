# ContentManagementApi

All URIs are relative to *http://localhost*

|Method | HTTP request | Description|
|------------- | ------------- | -------------|
|[**apiMediaEntriesPost**](#apimediaentriespost) | **POST** /api/media/entries | Create Media Entry (User)|
|[**apiMediaUploadPost**](#apimediauploadpost) | **POST** /api/media/upload | Upload Media File (User)|

# **apiMediaEntriesPost**
> apiMediaEntriesPost()

Creates a media entry (song/video) from an uploaded file.

### Example

```typescript
import {
    ContentManagementApi,
    Configuration
} from './api';

const configuration = new Configuration();
const apiInstance = new ContentManagementApi(configuration);

const { status, data } = await apiInstance.apiMediaEntriesPost();
```

### Parameters
This endpoint does not have any parameters.


### Return type

void (empty response body)

### Authorization

[bearerAuth](../README.md#bearerAuth)

### HTTP request headers

 - **Content-Type**: Not defined
 - **Accept**: Not defined


### HTTP response details
| Status code | Description | Response headers |
|-------------|-------------|------------------|
|**201** | Media entry created. |  -  |

[[Back to top]](#) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to Model list]](../README.md#documentation-for-models) [[Back to README]](../README.md)

# **apiMediaUploadPost**
> apiMediaUploadPost()

Uploads a raw audio/video file.

### Example

```typescript
import {
    ContentManagementApi,
    Configuration
} from './api';

const configuration = new Configuration();
const apiInstance = new ContentManagementApi(configuration);

let file: File; // (optional) (default to undefined)

const { status, data } = await apiInstance.apiMediaUploadPost(
    file
);
```

### Parameters

|Name | Type | Description  | Notes|
|------------- | ------------- | ------------- | -------------|
| **file** | [**File**] |  | (optional) defaults to undefined|


### Return type

void (empty response body)

### Authorization

[bearerAuth](../README.md#bearerAuth)

### HTTP request headers

 - **Content-Type**: multipart/form-data
 - **Accept**: Not defined


### HTTP response details
| Status code | Description | Response headers |
|-------------|-------------|------------------|
|**201** | File uploaded, returns a file handle/ID. |  -  |

[[Back to top]](#) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to Model list]](../README.md#documentation-for-models) [[Back to README]](../README.md)

